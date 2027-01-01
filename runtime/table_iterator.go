package runtime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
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

// isTransientTableIteratorError preserves cancellation semantics after an
// operator adds contextual information with fmt.Errorf("%w"). The general
// transient classifier also handles runtime-specific retryable failures;
// context cancellation/deadline must remain retryable through every wrapper.
func isTransientTableIteratorError(err error) bool {
	return isTransientEvaluationError(err) ||
		errors.Is(err, context.Canceled) ||
		errors.Is(err, context.DeadlineExceeded)
}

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
func transferTableIteratorRetainedReservations(iterator TableRowIterator, context *EvaluationContext, additional ...*retainedByteReservation) error {
	return transferTableIteratorRetainedReservationsWithRootSchema(iterator, context, false, additional...)
}

// transferTableIteratorRetainedReservationsWithRootSchema additionally permits
// the public Next boundary to move its own reusable schema index after rows
// have been published. Descendant validators keep the default cumulative-work
// policy, and parent-owned/EOF/unbudgeted scans never opt into root transfer.
func transferTableIteratorRetainedReservationsWithRootSchema(iterator TableRowIterator, context *EvaluationContext, allowRootSchemaTransfer bool, additional ...*retainedByteReservation) error {
	if context == nil {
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
	// Include the current operator's own retained token in the same atomic
	// handoff as its child subtree; a later independent transfer could leave
	// the parent and child charged to different EvaluationContexts.
	addAll(additional)
	rootValidator, _ := iterator.(*validatingTableIterator)
	var visit func(TableRowIterator)
	var visitEquality func(*valueEqualityState)
	visitEquality = func(state *valueEqualityState) {
		if state == nil {
			return
		}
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
			// Transfer a schema index only while its validator is still before
			// its first published row; later schema-cache charges are cumulative
			// validation work owned by the context that built the cache.
			// Parent-owned published rows remain attached to the child until
			// the parent consumes them, so their reservations move too. A public
			// row is released on same-context advance or detached to its original
			// caller before a different context's cursor reservations are moved.
			// LocalGroup's public output validator owns a schema cache
			// tied to the context that first opened that cache. Group moves
			// only its retained checkpoint; moving this outer cache would
			// incorrectly charge a later consumer for an earlier schema lookup.
			_, isLocalGroupRoot := it.inner.(*localGroupStreamingIterator)
			// Before the first row is published, move the schema cache with
			// the active cursor checkpoint unless a previous destination rejected
			// the atomic handoff. Once a row has been published, the reusable
			// schema lookup is cumulative work: keep its charge with the context
			// that built it while detachable operator reservations move. A
			// normalized pending row likewise keeps its reusable cache at origin.
			// LocalGroup's public root remains a separate long-lived cache owner.
			// A normalized pending row already owns the schema lookup result it
			// needs for publication, so only its retained allocation follows a
			// cross-context publication retry. A descendant validator that has
			// published any row keeps its reusable cache at the original owner;
			// the public root's own cache is the explicit exception above.
			isPublicRoot := rootValidator == it
			moveSchema := it.index == 0 || (allowRootSchemaTransfer && isPublicRoot)
			if !isLocalGroupRoot && moveSchema && !it.schemaReservationTransferRejected &&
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
			if it.workingSet != nil {
				add(it.workingSet.reservation)
			}
			addAll(it.callbackArgumentReservations)
			visit(it.inner)
		case *filterProjectTableIterator:
			if it.workingSet != nil {
				add(it.workingSet.reservation)
			}
			addAll(it.callbackArgumentReservations)
			visit(it.inner)
		case *transformTableIterator:
			if it.workingSet != nil {
				add(it.workingSet.reservation)
			}
			visit(it.inner)
		case *transformColumnsTableIterator:
			// TransformColumns may retain both a temporary row working set
			// and a completed output record while a parent operator holds the
			// child checkpoint across cancellation. Move both owners with the
			// rest of the iterator subtree before the parent resumes.
			if it.workingSet != nil {
				add(it.workingSet.reservation)
			}
			add(it.pendingResultReservation)
			visit(it.inner)
		case *expandListColumnIterator:
			// ExpandList can retain its source row owner, list cursor, and
			// per-row working set across cancellation. Its byte token and child
			// validator must follow the public cursor when a parent resumes this
			// subtree under a different EvaluationContext.
			if it.workingSet != nil {
				add(it.workingSet.reservation)
			}
			visit(it.inner)
			visit(it.pendingRowOwner)
		case *unpivotTableIterator:
			// Unpivot keeps a source-row working set alive between emitted
			// attribute rows. Move both working-set owners and the explicit
			// source-row owner together with its nested validator checkpoint.
			if it.workingSet != nil {
				add(it.workingSet.reservation)
			}
			if it.outputWorkingSet != nil {
				add(it.outputWorkingSet.reservation)
			}
			visit(it.inner)
			visit(it.pendingRowOwner)
		case *tableCombineIterator:
			// Combine owns the currently opened input iterator until its EOF
			// boundary. Traverse it so nested Unpivot/Expand reservations are
			// transferred even though Combine itself has no retained byte token.
			visit(it.current)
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
			// The fused Filter owns its predicate tuple reservations, while
			// Distinct comparer argument charges are cumulative work owned by
			// the EvaluationContext that invoked the comparer. Transfer only
			// the detachable Distinct index and the fused Filter's own state.
			addAll(it.callbackArgumentReservations)
			add(it.distinct.resourceReservation)
			visitEquality(it.distinct.pendingEquality)
			visit(it.inner)
		case *filterProjectDistinctTableIterator:
			// Distinct comparer argument charges are cumulative work owned by
			// their invoking context; only its detachable index moves on handoff.
			addAll(it.callbackArgumentReservations)
			add(it.distinct.resourceReservation)
			visitEquality(it.distinct.pendingEquality)
			visit(it.inner)
		case *projectDistinctTableIterator:
			add(it.distinct.resourceReservation)
			visitEquality(it.distinct.pendingEquality)
			visit(it.inner)
		case *distinctTableIterator:
			add(it.resourceReservation)
			visitEquality(it.pendingEquality)
			visit(it.inner)
		case *fillUpTableIterator:
			// FillUp retains its reverse-buffer reservation while it continues
			// pulling the source and while a parent retries the same checkpoint
			// under a new EvaluationContext. Move both the buffer token and the
			// still-owned source subtree as one parent-driven handoff.
			add(it.reservation)
			visit(it.sourceIterator)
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

// containsEquivalentIteratorCloseError compares retry diagnostics without
// treating a shared classification sentinel or matching leaf text as identity.
// Opaque contextual multi-errors are deduplicated only when their concrete
// wrapper type and complete rendered diagnostic match; distinct cleanup-step
// contexts remain visible even when they share a classification sentinel.
func sameTableIteratorCloseErrorIdentity(left, right error) bool {
	if left == nil || right == nil {
		return false
	}
	leftValue, rightValue := reflect.ValueOf(left), reflect.ValueOf(right)
	return leftValue.IsValid() && rightValue.IsValid() &&
		leftValue.Type() == rightValue.Type() && leftValue.Type().Comparable() &&
		leftValue.Interface() == rightValue.Interface()
}

func containsEquivalentIteratorCloseError(current, candidate error) bool {
	if current == nil || candidate == nil {
		return false
	}
	// The exact same wrapper is a retry duplicate. Independently-created
	// wrappers must not be collapsed merely because they share a broad
	// classification sentinel: distinct cleanup steps need visible context.
	// Opaque multi-error wrappers are compared by their full diagnostic below.
	if sameTableIteratorCloseErrorIdentity(current, candidate) {
		return true
	}
	if isTableIteratorJoinedError(current) {
		for _, child := range current.(interface{ Unwrap() []error }).Unwrap() {
			if containsEquivalentIteratorCloseError(child, candidate) {
				return true
			}
		}
		return false
	}
	if isTableIteratorJoinedError(candidate) {
		for _, child := range candidate.(interface{ Unwrap() []error }).Unwrap() {
			if containsEquivalentIteratorCloseError(current, child) {
				return true
			}
		}
		return false
	}
	// fmt.Errorf with multiple %w operands and custom contextual multi-errors
	// expose Unwrap() []error but are intentionally not split like errors.Join:
	// their outer message carries the cleanup operation identity. A retry
	// recreates the wrapper and leaf errors, so pointer identity is insufficient.
	// Require the same concrete wrapper type and the complete diagnostic text;
	// different resource steps retain their distinct context and causes.
	_, currentHasMany := current.(interface{ Unwrap() []error })
	_, candidateHasMany := candidate.(interface{ Unwrap() []error })
	if currentHasMany && candidateHasMany {
		if reflect.TypeOf(current) != reflect.TypeOf(candidate) {
			return false
		}
		return current.Error() == candidate.Error() ||
			sameTableIteratorCloseMultiErrorCauses(current, candidate)
	}
	currentWrapped, currentHasWrapper := current.(interface{ Unwrap() error })
	candidateWrapped, candidateHasWrapper := candidate.(interface{ Unwrap() error })
	// Two wrappers around the same leaf are normally retry duplicates. Keep
	// both only when their outer contexts identify different retained-resource
	// operations (for example, schema-index release vs pending-row release).
	// Generic attempt labels such as "first layer" and "retry layer" do not
	// identify independent resources and must still deduplicate by leaf cause.
	if currentHasWrapper && candidateHasWrapper {
		currentContext := tableIteratorCloseContextSignature(current)
		candidateContext := tableIteratorCloseContextSignature(candidate)
		// A shared context signature identifies the same cleanup operation.
		// Retries often allocate a fresh error value for the same refund failure,
		// so compare the normalized cause sets (including stable error text)
		// rather than requiring pointer identity. Different operation signatures
		// remain independent and are preserved above.
		if currentContext != candidateContext {
			return false
		}
		return sameTableIteratorCloseCauses(current, candidate)
	}
	if currentHasWrapper {
		return containsEquivalentIteratorCloseError(currentWrapped.Unwrap(), candidate)
	}
	if candidateHasWrapper {
		return containsEquivalentIteratorCloseError(current, candidateWrapped.Unwrap())
	}
	return false
}

// sameTableIteratorCloseMultiErrorCauses compares the direct causes carried by
// contextual multi-wrappers. The outer operation label is useful diagnostic
// context, but two owners can independently report the same unresolved refund
// cause while cleanup is retried through a nested ownership chain. Deduplicate
// that shared cause set even when the outer operation labels differ; keep
// wrappers whose underlying causes differ so independent failures remain visible.
func sameTableIteratorCloseMultiErrorCauses(left, right error) bool {
	leftMany, leftOK := left.(interface{ Unwrap() []error })
	rightMany, rightOK := right.(interface{ Unwrap() []error })
	if !leftOK || !rightOK {
		return false
	}
	leftCauses, rightCauses := leftMany.Unwrap(), rightMany.Unwrap()
	if len(leftCauses) != len(rightCauses) {
		return false
	}
	matchedRight := make([]bool, len(rightCauses))
	for _, leftCause := range leftCauses {
		matched := false
		for index, rightCause := range rightCauses {
			if matchedRight[index] {
				continue
			}
			if sameTableIteratorCloseErrorIdentity(leftCause, rightCause) ||
				(leftCause != nil && rightCause != nil && leftCause.Error() == rightCause.Error()) {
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

// tableIteratorCloseContextSignature extracts resource/operation identity
// from single-cause contextual wrappers. It intentionally ignores generic
// attempt wording ("first layer", "retry release") so the same leaf cause is
// deduplicated across retries, while preserving sibling resource operations.
func tableIteratorCloseContextSignature(err error) string {
	var signature []string
	for err != nil {
		wrapped, ok := err.(interface{ Unwrap() error })
		if !ok {
			break
		}
		inner := wrapped.Unwrap()
		if inner == nil {
			break
		}
		prefix := strings.TrimSpace(strings.TrimSuffix(err.Error(), inner.Error()))
		for _, field := range strings.FieldsFunc(strings.ToLower(prefix), func(r rune) bool {
			return !(r >= 'a' && r <= 'z')
		}) {
			switch field {
			case "schema", "index", "pending", "published", "returned", "row",
				"source", "reservation", "callback", "argument", "tuple",
				"equality", "child", "group", "cursor", "resource", "working",
				"set", "cache", "transient", "retained", "result", "slot":
				signature = append(signature, field)
			}
		}
		err = inner
	}
	return strings.Join(signature, " ")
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

// sameTableIteratorCloseCauseIdentities compares the identity of leaf causes.
// Unlike sameTableIteratorCloseCauses, it never equates independent errors just
// because they have the same text. This is the conservative comparison used
// when deciding whether a newly observed Close diagnostic is a retry duplicate.
func sameTableIteratorCloseCauseIdentities(left, right error) bool {
	leftCauses, rightCauses := tableIteratorCloseCauseSet(left), tableIteratorCloseCauseSet(right)
	if len(leftCauses) != len(rightCauses) {
		return false
	}
	matchedRight := make([]bool, len(rightCauses))
	for _, leftCause := range leftCauses {
		matched := false
		for index, rightCause := range rightCauses {
			if matchedRight[index] {
				continue
			}
			leftValue, rightValue := reflect.ValueOf(leftCause), reflect.ValueOf(rightCause)
			if leftValue.IsValid() && rightValue.IsValid() &&
				leftValue.Type() == rightValue.Type() && leftValue.Type().Comparable() &&
				leftValue.Interface() == rightValue.Interface() {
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
			if sameTableIteratorCloseErrorIdentity(leftCause, rightCause) || leftCause.Error() == rightCause.Error() {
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

// removeTableIteratorCloseCauseFromCleanupOnly removes an already-published
// terminal cause from a cleanup-only wrapper without dropping the wrapper's
// classification. The generic remover intentionally treats contextual
// multi-errors conservatively; here the cleanup-only wrapper is an explicit
// ownership boundary, so its payload can be filtered independently.
func removeTableIteratorCloseCauseFromCleanupOnly(result, excluded error) error {
	switch typed := result.(type) {
	case joinCleanupOnlyError:
		filtered := removeTableIteratorCloseCause(typed.err, excluded)
		if filtered == nil {
			return nil
		}
		return joinCleanupOnlyError{err: filtered}
	case *joinCleanupOnlyError:
		if typed == nil {
			return nil
		}
		filtered := removeTableIteratorCloseCause(typed.err, excluded)
		if filtered == nil {
			return nil
		}
		return joinCleanupOnlyError{err: filtered}
	default:
		// Only cleanup-only handoffs are retryable snapshots. A plain error in
		// completed history may be a permanent child Close diagnostic and must
		// survive a successful retry of an independent reservation/refund.
		return result
	}
}

// removeTableIteratorRetryAttemptCause removes only causes explicitly
// captured in a prior retry-attempt snapshot. Unlike the general diagnostic
// remover, it may unwrap contextual single-cause wrappers: those wrappers
// describe the failed attempt and must not keep that attempt alive after a
// successful retry. Independent joined causes (including permanent child
// diagnostics and the completing retry's diagnostic) are retained.
func removeTableIteratorRetryAttemptCause(result, excluded error) error {
	if result == nil || excluded == nil {
		return result
	}
	// Expand the prior-attempt snapshot first. It may itself be wrapped in
	// contextual errors (including joinCleanupOnlyError) before reaching the
	// individual attempt causes.
	if joined, ok := excluded.(interface{ Unwrap() []error }); ok {
		for _, cause := range joined.Unwrap() {
			result = removeTableIteratorRetryAttemptCause(result, cause)
		}
		return result
	}
	if wrapped, ok := excluded.(interface{ Unwrap() error }); ok {
		return removeTableIteratorRetryAttemptCause(result, wrapped.Unwrap())
	}
	if sameTableIteratorCloseCauses(result, excluded) {
		return nil
	}
	if joined, ok := result.(interface{ Unwrap() []error }); ok {
		var filtered error
		changed := false
		var remaining []error
		for _, cause := range joined.Unwrap() {
			next := removeTableIteratorRetryAttemptCause(cause, excluded)
			if !sameTableIteratorCloseCauses(next, cause) {
				changed = true
			}
			if next != nil {
				remaining = append(remaining, next)
			}
		}
		// ErrTableRetainedResourceCleanup classifies a retryable attempt; it
		// is not an independent completed diagnostic. When filtering retires
		// one branch of a contextual multi-error, do not leave that marker
		// attached to an unrelated permanent child cause.
		if changed {
			for _, cause := range remaining {
				if sameTableIteratorCloseCauses(cause, ErrTableRetainedResourceCleanup) {
					continue
				}
				filtered = appendTableIteratorCloseError(filtered, cause)
			}
			return filtered
		}
		for _, cause := range remaining {
			filtered = appendTableIteratorCloseError(filtered, cause)
		}
		return filtered
	}
	if wrapped, ok := result.(interface{ Unwrap() error }); ok {
		inner := wrapped.Unwrap()
		filtered := removeTableIteratorRetryAttemptCause(inner, excluded)
		if filtered == nil {
			return nil
		}
		if !sameTableIteratorCloseCauses(filtered, inner) {
			// The wrapper described the retired attempt, not the surviving
			// independent cause. Do not replay its stale contextual message.
			return filtered
		}
	}
	return result
}
func removeTableIteratorCloseCause(result, excluded error) error {
	if result == nil || excluded == nil {
		return result
	}
	// A cleanup-only handoff is a semantic ownership wrapper, not an
	// independent multi-error. Filter its payload while preserving the
	// retryable classification; otherwise its Error string can keep an
	// already-published operation cause visible even when Unwrap no longer
	// matches that cause.
	switch result.(type) {
	case joinCleanupOnlyError, *joinCleanupOnlyError:
		return removeTableIteratorCloseCauseFromCleanupOnly(result, excluded)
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
		// Contextual single-cause wrappers (for example
		// "Table.FillUp iterator close: <source Close error>") add useful
		// provenance, but do not represent an independent cleanup obligation.
		// When the wrapped cause was already included in the terminal result
		// published by Next, retire the wrapper too; otherwise an outer
		// validator replays the same completed source Close on explicit Close.
		if wrapped, ok := result.(interface{ Unwrap() error }); ok {
			if child := wrapped.Unwrap(); child != nil &&
				removeTableIteratorCloseCause(child, excluded) == nil {
				return nil
			}
		}
		return result
	}
	var filtered error
	for _, child := range result.(interface{ Unwrap() []error }).Unwrap() {
		filtered = appendTableIteratorCloseError(filtered, removeTableIteratorCloseCause(child, excluded))
	}
	return filtered
}

// tableIteratorHasComposedCloseDiagnostics reports whether an iterator is a
// retrying wrapper that owns and reconciles diagnostics from its descendants.
// Its pending errors are attempt-local at the parent boundary: after the
// wrapper completes cleanup, the parent must trust the wrapper's completing
// result rather than replaying the wrapper's previous aggregate.
func tableIteratorHasComposedCloseDiagnostics(iterator TableRowIterator) bool {
	switch it := iterator.(type) {
	case *filterTableIterator, *distinctTableIterator,
		*filterProjectTableIterator, *projectFilterTableIterator,
		*filterThenProjectDistinctTableIterator, *filterProjectDistinctTableIterator,
		*fusedFilterTableIterator, *projectDistinctTableIterator,
		*streamJoinIterator, *localGroupStreamingIterator, *groupLazyIterator,
		*windowTableIterator, *lastNTableIterator, *transformColumnsTableIterator,
		*renameTableRowsIterator, *demoteHeadersIterator:
		// These operators retain completed child Close history in closeErr,
		// separately from retryable pending-child diagnostics. A parent must
		// reconcile both channels when ownership completes so it preserves
		// stable diagnostics without promoting an earlier failed cleanup
		// attempt into permanent history.
		return true
	case *deferredTableIterator:
		// Deferred iterator creation is transparent to diagnostic ownership.
		return tableIteratorHasComposedCloseDiagnostics(it.inner)
	case *validatingTableIterator:
		// Iterate() places a validator around the semantic operator. The
		// validator is an ownership boundary, not a new diagnostic owner:
		// classify the wrapped operator so a retryable descendant refund or
		// cleanup-state probe panic is not promoted into LocalGroup.closeErr
		// merely because the validator sits between the two owners.
		return tableIteratorHasComposedCloseDiagnostics(it.inner)
	case *tableViewIterator:
		// Table.View forwards Close diagnostics without owning a separate
		// completed-diagnostic history.
		return tableIteratorHasComposedCloseDiagnostics(it.inner)
	default:
		return false
	}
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
// tableIteratorSingleUnderlyingError returns the unique leaf cause when an
// error tree contains only one underlying cause (possibly repeated through
// wrappers or errors.Join). It leaves genuinely independent multi-cause errors
// untouched. Lazy source factories use this to preserve their exact permanent
// initialization error identity across materialization and Close handoffs.
func tableIteratorSingleUnderlyingError(err error) error {
	if err == nil {
		return nil
	}
	var leaves []error
	var visit func(error)
	visit = func(current error) {
		if current == nil {
			return
		}
		if joined, ok := current.(interface{ Unwrap() []error }); ok {
			for _, child := range joined.Unwrap() {
				visit(child)
			}
			return
		}
		if wrapped, ok := current.(interface{ Unwrap() error }); ok {
			visit(wrapped.Unwrap())
			return
		}
		leaves = append(leaves, current)
	}
	visit(err)
	if len(leaves) == 0 {
		return err
	}
	first := leaves[0]
	for _, leaf := range leaves[1:] {
		if !errors.Is(first, leaf) || !errors.Is(leaf, first) {
			return err
		}
	}
	return first
}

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
// tableIteratorCleanupStateWithError is implemented by transparent owners
// that can encounter a descendant cleanup-state probe panic while answering
// the legacy boolean query. The error-aware path preserves that diagnostic
// across ownership boundaries instead of reducing it to "pending".
type tableIteratorCleanupStateWithError interface {
	tableIteratorCleanupPendingWithError() (bool, error)
}

func tableIteratorCleanupPendingSafely(iterator TableRowIterator) (pending bool, err error) {
	// A detached owner has no remaining cleanup work. Treat nil as complete
	// before applying the conservative rule for live iterators that do not
	// expose an explicit cleanup-state probe.
	if iterator == nil {
		return false, nil
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			pending = true
			err = fmt.Errorf("%w: %v", errTableIteratorCleanupStateProbePanicked, recovered)
		}
	}()
	if cleanup, ok := iterator.(tableIteratorCleanupStateWithError); ok {
		return cleanup.tableIteratorCleanupPendingWithError()
	}
	cleanup, ok := iterator.(tableIteratorCleanupState)
	if !ok || cleanup == nil {
		// Absent an explicit completed-cleanup signal, the owner must be
		// retained so a later Close can retry it.
		return true, nil
	}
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
// tableIteratorPanicCleanupState is an opt-in, side-effect-free snapshot of
// cleanup ownership that remains safe to query after Close panics. Ordinary
// cleanup probes are arbitrary callbacks and must not be re-entered after a
// panic; owners that can expose a previously recorded state may implement this
// narrower contract.
type tableIteratorPanicCleanupState interface {
	tableIteratorCleanupPendingAfterClosePanic() bool
}

func tableIteratorCleanupPendingAfterClosePanicSafely(iterator TableRowIterator) (pending bool, err error) {
	if iterator == nil {
		return false, nil
	}
	cleanup, ok := iterator.(tableIteratorPanicCleanupState)
	if !ok || cleanup == nil {
		return false, nil
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			pending = true
			err = fmt.Errorf("%w: panic-safe cleanup snapshot: %v", errTableIteratorCleanupStateProbePanicked, recovered)
		}
	}()
	return cleanup.tableIteratorCleanupPendingAfterClosePanic(), nil
}

func retainTableIteratorAfterCloseFailure(iterator TableRowIterator, closeErr error) (bool, error) {
	// A Close panic is a one-shot callback failure. Never re-enter the
	// ordinary cleanup-state probe: it is arbitrary user code. An iterator
	// may opt in to exposing a side-effect-free ownership snapshot captured
	// independently of the panicking Close callback.
	if isTableIteratorClosePanic(closeErr) {
		pending, stateErr := tableIteratorCleanupPendingAfterClosePanicSafely(iterator)
		return pending, stateErr
	}
	// A nested cleanup-state probe may already have panicked while a child
	// wrapper was deciding whether to retain its own source. Treat that result
	// as conservatively pending all the way up the ownership chain; probing
	// again from each parent would re-enter the same user implementation and
	// duplicate side effects/panics during one Close attempt.
	if errors.Is(closeErr, errTableIteratorCleanupStateProbePanicked) {
		return true, nil
	}
	// A successful Close completes an owner that does not expose an explicit
	// cleanup-state probe. The conservative unknown-state rule is needed after
	// a failed/ambiguous attempt, but must not turn a nil Close into an
	// indefinitely pending synthetic handoff.
	if closeErr == nil {
		if iterator == nil {
			return false, nil
		}
		if cleanup, ok := iterator.(tableIteratorCleanupState); !ok || cleanup == nil {
			return false, nil
		}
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
	return onlyTableIteratorDeferredCleanupCause(err)
}

// isOnlyTableIteratorCleanupHandoffError accepts diagnostics made entirely
// from synthetic deferred markers or the retained-resource sentinel emitted
// when Close returned nil but the child still reports pending ownership.
// Concrete Close failures (including mixed joins) must remain distinguishable.
func isOnlyTableIteratorCleanupHandoffError(err error) bool {
	return onlyTableIteratorCleanupHandoffCause(err)
}

func onlyTableIteratorCleanupHandoffCause(err error) bool {
	if err == nil {
		return false
	}
	if err == ErrTableRetainedResourceCleanup {
		return true
	}
	switch typed := err.(type) {
	case tableIteratorDeferredCleanupError, *tableIteratorDeferredCleanupError:
		return true
	case joinCleanupOnlyError:
		return onlyTableIteratorCleanupHandoffCause(typed.err)
	case *joinCleanupOnlyError:
		return typed != nil && onlyTableIteratorCleanupHandoffCause(typed.err)
	}
	if many, ok := err.(interface{ Unwrap() []error }); ok {
		children := many.Unwrap()
		if len(children) == 0 {
			return false
		}
		for _, child := range children {
			if !onlyTableIteratorCleanupHandoffCause(child) {
				return false
			}
		}
		return true
	}
	if one, ok := err.(interface{ Unwrap() error }); ok {
		return onlyTableIteratorCleanupHandoffCause(one.Unwrap())
	}
	return false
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
	switch typed := err.(type) {
	case tableIteratorDeferredCleanupError, *tableIteratorDeferredCleanupError:
		return true
	case joinCleanupOnlyError:
		// Inspect the wrapper's own payload without using errors.As: an
		// errors.Join containing this wrapper and a concrete sibling must
		// retain both branches during the all-synthetic classification.
		return onlyTableIteratorDeferredCleanupCause(typed.err)
	case *joinCleanupOnlyError:
		if typed == nil {
			return false
		}
		return onlyTableIteratorDeferredCleanupCause(typed.err)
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
// tableIteratorPendingCloseDiagnostic returns attempt-local cleanup causes
// retained by known cleanup owners. It is used when a parent observes only a
// pending-state boolean during a Next-triggered Close unwind; the boolean alone
// must not replace the concrete Close error already published by the child.
func tableIteratorDeferredCleanupDiagnostic(iterator TableRowIterator) error {
	if iterator == nil {
		return nil
	}
	switch it := iterator.(type) {
	case *filterThenProjectDistinctTableIterator:
		if it.skipChildCloseOnce || hasLocalGroupNextCloseHandoff(it.inner) {
			diagnostic := it.pendingChildErr
			if hasLocalGroupNextCloseHandoff(it.inner) {
				diagnostic = appendTableIteratorCloseError(diagnostic, tableIteratorPendingCloseDiagnostic(it.inner))
			}
			if diagnostic != nil {
				return diagnostic
			}
			return tableIteratorDeferredCleanupError{}
		}
	case *filterProjectDistinctTableIterator:
		if it.skipChildCloseOnce || hasLocalGroupNextCloseHandoff(it.inner) {
			diagnostic := it.pendingChildErr
			if hasLocalGroupNextCloseHandoff(it.inner) {
				diagnostic = appendTableIteratorCloseError(diagnostic, tableIteratorPendingCloseDiagnostic(it.inner))
			}
			if diagnostic != nil {
				return diagnostic
			}
			return tableIteratorDeferredCleanupError{}
		}
	}
	return nil
}

// tableIteratorPendingAttemptOnlyDiagnostic removes completed descendant
// history that a wrapper may have replayed inside its pending Close result.
// The parent still needs the attempt-local causes, but must not classify a
// stable child Close diagnostic as retryable merely because the wrapper's
// aggregate contains both.
func tableIteratorPendingAttemptOnlyDiagnostic(attempt error, child TableRowIterator) error {
	// Cleanup-state probe panics are synthetic observations made by the
	// parent boundary. They are never a child Close failure and must not be
	// copied into another owner's retry snapshot. Remove only the single-cause
	// wrappers created by the probe boundary; genuine multi-error wrappers
	// with additional cleanup causes remain intact.
	attempt = removeTableIteratorCleanupStateProbeError(attempt)
	return tableIteratorPendingAttemptExcludingDiagnostic(attempt, tableIteratorCompletedCloseDiagnostic(child))
}

// removeTableIteratorCleanupStateProbeError removes a synthetic cleanup-state
// probe failure through ordinary single-cause wrappers and errors.Join nodes.
// It deliberately does not split contextual multi-errors, which may represent
// an independent operation failure alongside the probe.
func removeTableIteratorCleanupStateProbeError(result error) error {
	if result == nil {
		return nil
	}
	if joined, ok := result.(interface{ Unwrap() []error }); ok {
		var filtered error
		for _, cause := range joined.Unwrap() {
			filtered = appendTableIteratorCloseError(filtered, removeTableIteratorCleanupStateProbeError(cause))
		}
		return filtered
	}
	if wrapped, ok := result.(interface{ Unwrap() error }); ok {
		cause := wrapped.Unwrap()
		filtered := removeTableIteratorCleanupStateProbeError(cause)
		if filtered == nil {
			return nil
		}
		// Rebuild from the filtered child so a probe nested beside an
		// independent joined cause is removed without losing that cause.
		// Context-only wrapper text is intentionally not retained here.
		return filtered
	}
	if errors.Is(result, errTableIteratorCleanupStateProbePanicked) {
		return nil
	}
	return result
}

func tableIteratorPendingAttemptExcludingDiagnostic(attempt, completed error) error {
	// Pending-attempt snapshots may be contextual multi-errors that combine
	// an already-completed leaf Close diagnostic with independent retryable
	// reservation refunds. The conservative Close-history filter deliberately
	// keeps such wrappers intact; attempt reconciliation must instead remove
	// only the completed causes and retain the still-pending siblings.
	return removeTableIteratorRetryAttemptCause(attempt, completed)
}

// tableIteratorPendingCloseAttemptDiagnostic returns only retryable attempt
// state. Unlike tableIteratorPendingCloseDiagnostic, it deliberately excludes
// completed closeErr history so a successful retry cannot erase an unrelated
// diagnostic that was completed before the pending attempt began.
func tableIteratorPendingCloseAttemptDiagnostic(iterator TableRowIterator) error {
	if iterator == nil {
		return nil
	}
	switch it := iterator.(type) {
	case *recordFromTableRequiredFieldsIterator:
		return tableIteratorPendingCloseAttemptDiagnostic(it.inner)
	case *validatingTableIterator:
		// Close may retain a failed child.Close result in closeErr while the
		// child remains attached for a later retry. That result is an attempt
		// diagnostic, not completed history. Keep independently completed
		// descendant Close causes in the completed channel by subtracting the
		// child's own completed snapshot before exposing the validator's
		// retained Close result as pending work.
		var retainedCloseAttempt error
		if it.inner != nil {
			retainedCloseAttempt = removeTableIteratorRetryAttemptCause(
				it.closeErr, tableIteratorCompletedCloseDiagnostic(it.inner),
			)
			retainedCloseAttempt = removeTableIteratorCleanupStateProbeError(retainedCloseAttempt)
		}
		return appendTableIteratorCloseError(
			appendTableIteratorCloseError(
				appendTableIteratorCloseError(
					tableIteratorPendingAttemptOnlyDiagnostic(it.pendingChildErr, it),
					it.indexReleaseErr,
				),
				it.pendingRowReleaseErr,
			),
			appendTableIteratorCloseError(
				retainedCloseAttempt,
				tableIteratorPendingCloseAttemptDiagnostic(it.inner),
			),
		)
	case *filterThenProjectDistinctTableIterator:
		return appendTableIteratorCloseError(tableIteratorPendingAttemptOnlyDiagnostic(it.pendingChildErr, it), tableIteratorPendingCloseAttemptDiagnostic(it.inner))
	case *filterProjectDistinctTableIterator:
		return appendTableIteratorCloseError(tableIteratorPendingAttemptOnlyDiagnostic(it.pendingChildErr, it), tableIteratorPendingCloseAttemptDiagnostic(it.inner))
	case *localGroupStreamingIterator:
		var equalityAttempt error
		if it.candidateEquality != nil {
			equalityAttempt = it.candidateEquality.pendingCloseAttemptDiagnostic()
		}
		attempt := appendTableIteratorCloseError(
			appendTableIteratorCloseError(
				appendTableIteratorCloseError(
					appendTableIteratorCloseError(
						tableIteratorPendingAttemptOnlyDiagnostic(it.pendingChildErr, it),
						tableIteratorPendingAttemptExcludingDiagnostic(
							it.pendingCloseHandoffErr, tableIteratorCompletedCloseDiagnostic(it),
						),
					),
					it.reservationReleaseErr,
				),
				equalityAttempt,
			),
			tableIteratorPendingCloseAttemptDiagnostic(it.inner),
		)
		// Descendant attempt snapshots can repeat a leaf Close error that this
		// LocalGroup already classified as completed. Apply the exclusion after
		// recursively collecting every pending owner so the attempt channel
		// contains only retryable cleanup work.
		return tableIteratorPendingAttemptExcludingDiagnostic(
			attempt, it.completedChildCloseErr,
		)
	case *streamJoinIterator:
		// closeErr is durable completed-child history and is intentionally
		// excluded from this attempt-only snapshot. A Close result may replay
		// that history alongside a retryable child/refund failure; subtract the
		// completed left-child snapshot before exposing the attempt channel.
		var equalityAttempt error
		if it.pendingEquality != nil {
			equalityAttempt = it.pendingEquality.pendingCloseAttemptDiagnostic()
		}
		return appendTableIteratorCloseError(
			appendTableIteratorCloseError(
				appendTableIteratorCloseError(
					tableIteratorPendingAttemptOnlyDiagnostic(it.pendingChildErr, it),
					it.closeCleanupErr,
				),
				it.resourceCleanupErr,
			),
			appendTableIteratorCloseError(
				tableIteratorPendingCloseAttemptDiagnostic(it.left),
				equalityAttempt,
			),
		)
	case *filterTableIterator:
		return appendTableIteratorCloseError(tableIteratorPendingAttemptOnlyDiagnostic(it.pendingChildErr, it), tableIteratorPendingCloseAttemptDiagnostic(it.inner))
	case *projectFilterTableIterator:
		return appendTableIteratorCloseError(tableIteratorPendingAttemptOnlyDiagnostic(it.pendingChildErr, it), tableIteratorPendingCloseAttemptDiagnostic(it.inner))
	case *filterProjectTableIterator:
		return appendTableIteratorCloseError(tableIteratorPendingAttemptOnlyDiagnostic(it.pendingChildErr, it), tableIteratorPendingCloseAttemptDiagnostic(it.inner))
	case *fusedFilterTableIterator:
		return appendTableIteratorCloseError(tableIteratorPendingAttemptOnlyDiagnostic(it.pendingChildErr, it), tableIteratorPendingCloseAttemptDiagnostic(it.inner))
	case *distinctTableIterator:
		return appendTableIteratorCloseError(
			appendTableIteratorCloseError(tableIteratorPendingAttemptOnlyDiagnostic(it.pendingChildErr, it), it.resourceReleaseErr),
			tableIteratorPendingCloseAttemptDiagnostic(it.inner),
		)
	case *projectDistinctTableIterator:
		return appendTableIteratorCloseError(
			appendTableIteratorCloseError(tableIteratorPendingAttemptOnlyDiagnostic(it.pendingChildErr, it), it.distinct.resourceReleaseErr),
			tableIteratorPendingCloseAttemptDiagnostic(it.inner),
		)
	case *windowTableIterator:
		return appendTableIteratorCloseError(tableIteratorPendingAttemptOnlyDiagnostic(it.pendingChildErr, it), tableIteratorPendingCloseAttemptDiagnostic(it.inner))
	case *transformTableIterator:
		return appendTableIteratorCloseError(tableIteratorPendingAttemptOnlyDiagnostic(it.pendingChildErr, it), tableIteratorPendingCloseAttemptDiagnostic(it.inner))
	case *lastNTableIterator:
		return appendTableIteratorCloseError(tableIteratorPendingAttemptOnlyDiagnostic(it.pendingChildErr, it), tableIteratorPendingCloseAttemptDiagnostic(it.inner))
	case *deferredTableIterator:
		return tableIteratorPendingCloseAttemptDiagnostic(it.inner)
	case *transformColumnsTableIterator:
		return appendTableIteratorCloseError(tableIteratorPendingAttemptOnlyDiagnostic(it.pendingChildErr, it), tableIteratorPendingCloseAttemptDiagnostic(it.inner))
	case *expandListColumnIterator:
		return appendTableIteratorCloseError(tableIteratorPendingAttemptOnlyDiagnostic(it.closeRetryErr, it.inner), tableIteratorPendingCloseAttemptDiagnostic(it.inner))
	case *expandTableColumnIterator:
		return appendTableIteratorCloseError(
			tableIteratorPendingAttemptOnlyDiagnostic(it.outerCloseErr, it.outer),
			appendTableIteratorCloseError(
				tableIteratorPendingCloseAttemptDiagnostic(it.outer),
				tableIteratorPendingCloseAttemptDiagnostic(it.nested),
			),
		)
	case *tableViewIterator:
		return tableIteratorPendingCloseAttemptDiagnostic(it.inner)
	case *conditionTableIterator:
		return appendTableIteratorCloseError(tableIteratorPendingAttemptOnlyDiagnostic(it.pendingChildErr, it), tableIteratorPendingCloseAttemptDiagnostic(it.inner))
	case *renameTableRowsIterator:
		return tableIteratorPendingCloseAttemptDiagnostic(it.inner)
	case *demoteHeadersIterator:
		return tableIteratorPendingCloseAttemptDiagnostic(it.inner)
	case *groupLazyIterator:
		// Use the reconciled completed-history view. Building this snapshot
		// directly from closeErr can include a cached pending child handoff,
		// causing the exclusion below to hide the very attempt a parent must
		// retire after a successful retry.
		completed := tableIteratorCompletedCloseDiagnostic(it)
		return appendTableIteratorCloseError(
			tableIteratorPendingAttemptExcludingDiagnostic(it.pendingChildErr, completed),
			appendTableIteratorCloseError(
				tableIteratorPendingCloseAttemptDiagnostic(it.sourceIterator),
				tableIteratorPendingCloseAttemptDiagnostic(it.inner),
			),
		)
	}
	return nil
}

func tableIteratorCompletedCloseDiagnostic(iterator TableRowIterator) error {
	if iterator == nil {
		return nil
	}
	switch it := iterator.(type) {
	case *recordFromTableRequiredFieldsIterator:
		return appendTableIteratorCloseError(it.closeErr, tableIteratorCompletedCloseDiagnostic(it.inner))
	case *validatingTableIterator:
		// A validator can cache a child Close handoff in closeErr while the
		// child still owns retryable cleanup. That cache is not completed
		// history until the attempt resolves. Exclude the live attempt channel
		// here; independently completed descendant diagnostics remain visible
		// through the recursive child snapshot below.
		attempt := tableIteratorPendingAttemptExcludingDiagnostic(
			removeTableIteratorCleanupStateProbeError(it.pendingChildErr),
			tableIteratorCompletedCloseDiagnostic(it.inner),
		)
		attempt = appendTableIteratorCloseError(attempt, it.indexReleaseErr)
		attempt = appendTableIteratorCloseError(attempt, it.pendingRowReleaseErr)
		attempt = appendTableIteratorCloseError(attempt, tableIteratorPendingCloseAttemptDiagnostic(it.inner))
		attempt = appendTableIteratorCloseError(attempt, it.completedCloseHandoffErr)
		// A retained validator Close result is a live retry attempt while
		// the child remains attached. Keep it out of completed history just
		// as the pending-attempt accessor exposes it to retry owners.
		var retainedCloseAttempt error
		if it.inner != nil {
			retainedCloseAttempt = removeTableIteratorRetryAttemptCause(
				it.closeErr, tableIteratorCompletedCloseDiagnostic(it.inner),
			)
			retainedCloseAttempt = removeTableIteratorCleanupStateProbeError(retainedCloseAttempt)
		}
		attempt = appendTableIteratorCloseError(attempt, retainedCloseAttempt)
		closeErr := removeTableIteratorRetryAttemptCause(it.closeErr, attempt)
		closeErr = removeTableIteratorCleanupStateProbeError(closeErr)
		completed := tableIteratorCompletedCloseDiagnostic(it.inner)
		completed = removeTableIteratorRetryAttemptCause(completed, it.completedCloseHandoffErr)
		completed = removeTableIteratorCleanupStateProbeError(completed)
		// finish marks a pure completed child Close result as already
		// published through terminalErr so Close does not report it twice.
		// That result is still completed Close history for semantic owners
		// such as LocalGroup, which must defer it until after final-row output.
		if it.terminalErrReportedToClose && !it.completedCloseOnlyReportedToClose {
			// A cleanup-only Join EOF may surface a completed source-Close
			// diagnostic through terminalErr. When Next also carried a stable
			// operation failure, however, only the independent Close remainder
			// belongs in completed history. Replaying the operation-only cause
			// here lets semantic parents copy it into their own Close channel.
			stableOperationErr := tableIteratorStableTerminalError(it.inner)
			if stableOperationErr == nil && it.semanticLocalGroupAtTerminal != nil {
				stableOperationErr = tableIteratorStableTerminalError(it.semanticLocalGroupAtTerminal.inner)
			}
			// The child may detach its semantic LocalGroup before this
			// diagnostic snapshot is queried. In that case the validator's
			// terminalErr is already the operation-only cause captured by
			// finish; use that durable snapshot rather than reclassifying it
			// as completed Close history.
			if stableOperationErr == nil &&
				(it.inner != nil || it.semanticLocalGroupAtTerminal != nil) {
				// terminalErr is an operation-only fallback only while there is
				// an attached child (or a retained semantic owner) whose stable
				// terminal channel could have been captured by finish. With no
				// owner at all, a directly published EOF Close diagnostic has no
				// independent operation provenance and must remain completed
				// Close history instead of being subtracted from itself.
				stableOperationErr = it.terminalErr
			}
			completedTerminalErr := removeTableIteratorCloseCause(it.terminalErr, stableOperationErr)
			completed = appendTableIteratorCloseError(completed, completedTerminalErr)
		}
		return appendTableIteratorCloseError(closeErr, completed)
	case *fillUpTableIterator:
		// FillUp's terminal Next result already publishes its completed source
		// Close diagnostic. Do not promote that same error into a parent's
		// completed-child history, or a later explicit Close will replay it.
		if it.terminalErr != nil {
			return nil
		}
		return it.closeErr
	case *localGroupStreamingIterator:
		// Once every LocalGroup cleanup owner has detached, closeErr is the
		// reconciled durable history. Do not reclassify that completed result
		// using the now-retired child handoff: it may contain a permanent leaf
		// Close diagnostic that was first published alongside a refund failure.
		if it.inner == nil && it.pendingChildErr == nil &&
			it.retainedReservation == nil && it.candidateEquality == nil {
			completed := appendTableIteratorCloseError(it.completedEqualityCloseErr, it.completedChildCloseErr)
			return appendTableIteratorCloseError(it.closeErr, completed)
		}
		// While any owner remains pending, exclude the live handoff and expose
		// only independently completed diagnostics.
		attempt := tableIteratorPendingAttemptExcludingDiagnostic(
			removeTableIteratorCleanupStateProbeError(it.pendingChildErr),
			tableIteratorCompletedCloseDiagnostic(it.inner),
		)
		attempt = appendTableIteratorCloseError(attempt, it.pendingCloseHandoffErr)
		attempt = appendTableIteratorCloseError(attempt, it.retiredCloseHandoffErr)
		attempt = appendTableIteratorCloseError(attempt, it.reservationReleaseErr)
		attempt = appendTableIteratorCloseError(attempt, tableIteratorPendingCloseAttemptDiagnostic(it.inner))
		closeErr := removeTableIteratorRetryAttemptCause(it.closeErr, attempt)
		closeErr = removeTableIteratorCleanupStateProbeError(closeErr)
		completed := tableIteratorCompletedCloseDiagnostic(it.inner)
		completed = appendTableIteratorCloseError(completed, it.completedChildCloseErr)
		completed = appendTableIteratorCloseError(completed, it.completedEqualityCloseErr)
		closeErr = appendTableIteratorCloseError(closeErr, completed)
		return closeErr
	case *streamJoinIterator:
		completed := appendTableIteratorCloseError(
			it.closeErr, tableIteratorCompletedCloseDiagnostic(it.left),
		)
		// Completed probe Close history remains observable at the Join's
		// direct Close boundary. A parent validating iterator that has already
		// published the same cleanup-only Next result applies its own narrower
		// suppression using completedCloseOnlyReportedToClose.
		if it.pendingEquality != nil {
			completed = appendTableIteratorCloseError(
				completed, it.pendingEquality.cleanupErr,
			)
			completed = appendTableIteratorCloseError(
				completed, it.pendingEquality.terminalErr,
			)
		}
		return completed
	case *filterThenProjectDistinctTableIterator:
		return appendTableIteratorCloseError(
			appendTableIteratorCloseError(it.closeErr, it.distinct.closeErr),
			tableIteratorCompletedCloseDiagnostic(it.inner),
		)
	case *filterProjectDistinctTableIterator:
		return appendTableIteratorCloseError(
			appendTableIteratorCloseError(it.closeErr, it.distinct.closeErr),
			tableIteratorCompletedCloseDiagnostic(it.inner),
		)
	case *filterTableIterator:
		return appendTableIteratorCloseError(it.closeErr, tableIteratorCompletedCloseDiagnostic(it.inner))
	case *projectFilterTableIterator:
		return appendTableIteratorCloseError(it.closeErr, tableIteratorCompletedCloseDiagnostic(it.inner))
	case *filterProjectTableIterator:
		return appendTableIteratorCloseError(
			appendTableIteratorCloseError(it.closeErr, it.semanticCompletedCloseErr),
			tableIteratorCompletedCloseDiagnostic(it.inner),
		)
	case *fusedFilterTableIterator:
		return appendTableIteratorCloseError(it.closeErr, tableIteratorCompletedCloseDiagnostic(it.inner))
	case *distinctTableIterator:
		return appendTableIteratorCloseError(it.closeErr, tableIteratorCompletedCloseDiagnostic(it.inner))
	case *projectDistinctTableIterator:
		return appendTableIteratorCloseError(it.distinct.closeErr, tableIteratorCompletedCloseDiagnostic(it.inner))
	case *windowTableIterator:
		return appendTableIteratorCloseError(it.closeErr, tableIteratorCompletedCloseDiagnostic(it.inner))
	case *transformTableIterator:
		return appendTableIteratorCloseError(it.closeErr, tableIteratorCompletedCloseDiagnostic(it.inner))
	case *lastNTableIterator:
		return appendTableIteratorCloseError(it.closeErr, tableIteratorCompletedCloseDiagnostic(it.inner))
	case *transformColumnsTableIterator:
		return appendTableIteratorCloseError(it.closeErr, tableIteratorCompletedCloseDiagnostic(it.inner))
	case *renameTableRowsIterator:
		return appendTableIteratorCloseError(it.closeErr, tableIteratorCompletedCloseDiagnostic(it.inner))
	case *demoteHeadersIterator:
		return appendTableIteratorCloseError(it.closeErr, tableIteratorCompletedCloseDiagnostic(it.inner))
	case *groupLazyIterator:
		completedChildren := appendTableIteratorCloseError(
			tableIteratorCompletedCloseDiagnostic(it.sourceIterator),
			tableIteratorCompletedCloseDiagnostic(it.inner),
		)
		// GroupLazy may cache the full result of a failed child Close while
		// retaining that child for a later retry. Do not expose that attempt
		// cache as completed history: retire only the child's live attempt
		// snapshot, preserving any independently completed leaf diagnostic.
		pendingAttempt := tableIteratorPendingAttemptExcludingDiagnostic(
			removeTableIteratorCleanupStateProbeError(it.pendingChildErr),
			completedChildren,
		)
		pendingAttempt = appendTableIteratorCloseError(
			pendingAttempt, tableIteratorPendingCloseAttemptDiagnostic(it.sourceIterator),
		)
		pendingAttempt = appendTableIteratorCloseError(
			pendingAttempt, tableIteratorPendingCloseAttemptDiagnostic(it.inner),
		)
		closeErr := removeTableIteratorRetryAttemptCause(it.closeErr, pendingAttempt)
		closeErr = removeTableIteratorCleanupStateProbeError(closeErr)
		return appendTableIteratorCloseError(closeErr, completedChildren)
	case *deferredTableIterator:
		return tableIteratorCompletedCloseDiagnostic(it.inner)
	case *tableViewIterator:
		return tableIteratorCompletedCloseDiagnostic(it.inner)
	case *conditionTableIterator:
		return tableIteratorCompletedCloseDiagnostic(it.inner)
	}
	return nil
}

func tableIteratorPendingCloseDiagnostic(iterator TableRowIterator) error {
	if iterator == nil {
		return nil
	}
	switch it := iterator.(type) {
	case *validatingTableIterator:
		closeErr := it.closeErr
		pendingErr := it.pendingChildErr
		// Once Next has published an operation-only terminal cause, that cause
		// is not part of this validator's pending cleanup handoff. A parent
		// collecting descendant Close diagnostics must not copy the read error
		// into its own Close channel. Pure completed-Close terminal results are
		// different: their explicit Close replay remains intentional.
		if it.terminalErrReportedToClose && !it.completedCloseOnlyReportedToClose {
			closeErr = removeTableIteratorCloseCause(closeErr, it.terminalErr)
			pendingErr = removeTableIteratorCloseCause(pendingErr, it.terminalErr)
		}
		diagnostic := appendTableIteratorCloseError(closeErr, pendingErr)
		diagnostic = appendTableIteratorCloseError(
			diagnostic, tableIteratorPendingCloseDiagnostic(it.inner),
		)
		// The descendant walk above is part of this validator's public
		// pending-cleanup snapshot too. Filtering only this wrapper's local
		// channels is insufficient when a nested LocalGroup/Deferred/Fused
		// owner still exposes the already-published operation cause. Apply
		// the operation exclusion after composing the complete descendant
		// diagnostic so no deeper channel can reintroduce it.
		if it.terminalErrReportedToClose && !it.completedCloseOnlyReportedToClose {
			diagnostic = removeTableIteratorCloseCause(diagnostic, it.terminalErr)
		}
		return diagnostic
	case *filterThenProjectDistinctTableIterator:
		return appendTableIteratorCloseError(it.pendingChildErr, tableIteratorPendingCloseDiagnostic(it.inner))
	case *filterProjectDistinctTableIterator:
		return appendTableIteratorCloseError(it.pendingChildErr, tableIteratorPendingCloseDiagnostic(it.inner))
	case *localGroupStreamingIterator:
		// LocalGroup may complete its source Close while publishing the final
		// row. In that case the source is detached and cleanup is no longer
		// pending, but the completed Close failure remains in closeErr. An
		// ancestor consuming the Next-owned handoff must still publish that
		// durable diagnostic to its caller instead of treating the handoff as
		// an empty marker.
		diagnostic := appendTableIteratorCloseError(
			appendTableIteratorCloseError(it.closeErr, it.pendingChildErr),
			tableIteratorPendingCloseDiagnostic(it.inner),
		)
		// pendingChildErr can be a joined Next+Close result captured while
		// the descendant validator was unwinding a source read failure. The
		// operation cause belongs to LocalGroup's stable terminal channel,
		// not to its pending Close handoff. Filter it after composing every
		// descendant channel so nested wrappers cannot reintroduce the
		// already-published read error into a later explicit Close.
		return removeTableIteratorCloseCause(
			diagnostic, tableIteratorStableTerminalError(it),
		)
	case *streamJoinIterator:
		// closeErr contains durable diagnostics from child Close attempts that
		// completed even if a sibling refund kept Join itself pending. Keep it
		// separate from tableIteratorPendingCloseAttemptDiagnostic below, so a
		// parent can remove the previous retry handoff without erasing a stable
		// leaf Close diagnostic. closeCleanupErr and pendingChildErr describe
		// the current/retryable cleanup boundary.
		return appendTableIteratorCloseError(
			appendTableIteratorCloseError(it.closeCleanupErr, it.resourceCleanupErr),
			appendTableIteratorCloseError(
				it.pendingChildErr,
				tableIteratorPendingCloseAttemptDiagnostic(it.left),
			),
		)
	case *filterTableIterator:
		return appendTableIteratorCloseError(
			appendTableIteratorCloseError(it.closeErr, it.pendingChildErr),
			tableIteratorPendingCloseDiagnostic(it.inner),
		)
	case *projectFilterTableIterator:
		return appendTableIteratorCloseError(
			appendTableIteratorCloseError(it.closeErr, it.pendingChildErr),
			tableIteratorPendingCloseDiagnostic(it.inner),
		)
	case *filterProjectTableIterator:
		return appendTableIteratorCloseError(
			appendTableIteratorCloseError(it.closeErr, it.pendingChildErr),
			tableIteratorPendingCloseDiagnostic(it.inner),
		)
	case *fusedFilterTableIterator:
		return appendTableIteratorCloseError(
			appendTableIteratorCloseError(it.closeErr, it.pendingChildErr),
			tableIteratorPendingCloseDiagnostic(it.inner),
		)
	case *distinctTableIterator:
		return appendTableIteratorCloseError(
			appendTableIteratorCloseError(
				appendTableIteratorCloseError(it.closeErr, it.pendingChildErr),
				it.resourceReleaseErr,
			),
			tableIteratorPendingCloseDiagnostic(it.inner),
		)
	case *projectDistinctTableIterator:
		return appendTableIteratorCloseError(
			appendTableIteratorCloseError(
				appendTableIteratorCloseError(it.closeErr, it.pendingChildErr),
				it.distinct.resourceReleaseErr,
			),
			tableIteratorPendingCloseDiagnostic(it.inner),
		)
	case *windowTableIterator:
		return appendTableIteratorCloseError(
			appendTableIteratorCloseError(it.closeErr, it.pendingChildErr),
			tableIteratorPendingCloseDiagnostic(it.inner),
		)
	case *transformTableIterator:
		return appendTableIteratorCloseError(
			appendTableIteratorCloseError(it.closeErr, it.pendingChildErr),
			tableIteratorPendingCloseDiagnostic(it.inner),
		)
	case *lastNTableIterator:
		return appendTableIteratorCloseError(
			appendTableIteratorCloseError(it.closeErr, it.pendingChildErr),
			tableIteratorPendingCloseDiagnostic(it.inner),
		)
	case *deferredTableIterator:
		return tableIteratorPendingCloseDiagnostic(it.inner)
	case *transformColumnsTableIterator:
		return appendTableIteratorCloseError(
			appendTableIteratorCloseError(it.closeErr, it.pendingChildErr),
			tableIteratorPendingCloseDiagnostic(it.inner),
		)
	case *expandListColumnIterator:
		return appendTableIteratorCloseError(it.closeRetryErr, tableIteratorPendingCloseDiagnostic(it.inner))
	case *expandTableColumnIterator:
		return appendTableIteratorCloseError(
			appendTableIteratorCloseError(it.nestedCloseErr, it.outerCloseErr),
			appendTableIteratorCloseError(
				tableIteratorPendingCloseDiagnostic(it.outer),
				tableIteratorPendingCloseDiagnostic(it.nested),
			),
		)
	case *tableViewIterator:
		return tableIteratorPendingCloseDiagnostic(it.inner)
	case *conditionTableIterator:
		return appendTableIteratorCloseError(it.pendingChildErr, tableIteratorPendingCloseDiagnostic(it.inner))
	case *renameTableRowsIterator:
		return appendTableIteratorCloseError(it.closeErr, tableIteratorPendingCloseDiagnostic(it.inner))
	case *demoteHeadersIterator:
		return appendTableIteratorCloseError(it.closeErr, tableIteratorPendingCloseDiagnostic(it.inner))
	case *groupLazyIterator:
		return appendTableIteratorCloseError(
			appendTableIteratorCloseError(it.closeErr, it.pendingChildErr),
			appendTableIteratorCloseError(
				tableIteratorPendingCloseDiagnostic(it.sourceIterator),
				tableIteratorPendingCloseDiagnostic(it.inner),
			),
		)
	}
	return nil
}

func closeTableIteratorOnceAttempt(inner *TableRowIterator, closeErr *error) (attemptErr error) {
	if inner == nil || *inner == nil {
		return nil
	}
	child := *inner
	// Snapshot completed history separately from the retryable attempt. A
	// mixed handoff can publish a permanent leaf Close diagnostic alongside
	// a refundable reservation failure; retrying the reservation must retire
	// only the latter, not erase the already-completed leaf diagnostic.
	priorCompletedDiagnostic := tableIteratorCompletedCloseDiagnostic(child)
	// Snapshot the child's retryable diagnostic before invoking Close. A
	// successful retry completes that pending attempt; its earlier failure or
	// cleanup-state probe panic must be removed from any parent history that
	// was populated by an intermediate wrapper during the handoff.
	priorPendingDiagnostic := tableIteratorPendingCloseAttemptDiagnostic(child)
	// A pending handoff can be a contextual multi-error containing both
	// completed child history and independent retryable refund failures.
	// The conservative Close-history remover keeps that wrapper indivisible,
	// which would classify the completed leaf cause as attempt-only and erase
	// it from priorCompletedStableDiagnostic below. Split only the completed
	// causes here, preserving the retryable siblings for the next Close.
	priorPendingAttemptOnly := tableIteratorPendingAttemptExcludingDiagnostic(
		priorPendingDiagnostic, priorCompletedDiagnostic,
	)
	priorCompletedStableDiagnostic := removeTableIteratorRetryAttemptCause(
		priorCompletedDiagnostic, priorPendingAttemptOnly,
	)
	priorCompletedStableDiagnostic = removeTableIteratorCleanupStateProbeError(
		priorCompletedStableDiagnostic,
	)
	err := invokeTableIteratorClose(child)
	if err == nil {
		// Close may deliberately defer one child boundary (for example, after
		// Next has already attempted EOF cleanup). A nil Close result is not
		// sufficient evidence that ownership can be detached: the optional
		// cleanup-state contract is authoritative when it is available.
		pending, stateErr := retainTableIteratorAfterCloseFailure(child, nil)
		if pending || stateErr != nil {
			// A wrapper can report nil while retaining a child whose most
			// recent Close produced a concrete retryable diagnostic. Preserve
			// that attempt-local cause alongside the synthetic ownership marker.
			// Preserve concrete diagnostics from every known owner in the
			// retained wrapper chain. Looking only at the immediate child's
			// pendingChildErr loses the source Close failure when a transparent
			// adapter (Filter, Project, Distinct, etc.) sits between this owner
			// and the iterator that recorded the failed attempt.
			diagnostic := errors.Join(
				tableIteratorDeferredCleanupError{},
				tableIteratorPendingCloseDiagnostic(child),
			)
			return errors.Join(diagnostic, stateErr)
		}
		*inner = nil
		// The previous pending snapshot is attempt-local once ownership ends.
		// Remove it from the parent's permanent history before copying the
		// child's durable completed-close history. Some composed wrappers
		// finish cleanup with a nil retry result while retaining an independent
		// Close diagnostic in their durable diagnostic channel.
		*closeErr = removeTableIteratorRetryAttemptCause(*closeErr, priorPendingAttemptOnly)
		completedDiagnostic := tableIteratorCompletedCloseDiagnostic(child)
		// A wrapper may have copied a failed in-flight Close attempt or the
		// synthetic cleanup-state probe panic into its durable view while the
		// child was pending. Once ownership completes, neither belongs in
		// completed history: preserve only diagnostics independent of the
		// attempt that this retry just resolved. The retry-specific remover
		// descends through the cleanup-only/context wrappers in these caches.
		completedDiagnostic = removeTableIteratorRetryAttemptCause(completedDiagnostic, priorPendingAttemptOnly)
		completedDiagnostic = removeTableIteratorCleanupStateProbeError(completedDiagnostic)
		// The child's completed channel may have been temporarily obscured by
		// a composed wrapper's pending handoff. Preserve the pre-retry snapshot
		// independently so resolving that handoff cannot erase permanent history.
		completedDiagnostic = appendTableIteratorCloseError(
			completedDiagnostic, priorCompletedStableDiagnostic,
		)
		*closeErr = appendTableIteratorCloseError(*closeErr, completedDiagnostic)
		// A child can complete successfully on a retry while still exposing
		// a recovered diagnostic for direct callers. Remove that history from
		// any parent diagnostic cached by an earlier cleanup attempt.
		if recovered, ok := child.(interface{ tableIteratorRecoveredReservationCloseDiagnostic() error }); ok {
			if diagnostic := recovered.tableIteratorRecoveredReservationCloseDiagnostic(); diagnostic != nil {
				*closeErr = removeTableIteratorRetryAttemptCause(*closeErr, diagnostic)
			}
		}
		return nil
	}
	pending, stateErr := retainTableIteratorAfterCloseFailure(child, err)
	if pending {
		// A retained wrapper may return only its generic cleanup sentinel while
		// a descendant still owns the concrete source Close failure. Preserve
		// that diagnostic on the retryable path just as we do when Close returns
		// nil but the cleanup-state probe reports pending ownership.
		// The Close result may already contain the child's pending snapshot
		// and the cleanup-state probe error. Add only causes not represented in
		// that result, otherwise each owner boundary duplicates the same
		// failure as it propagates through Join -> Distinct -> Group.
		// The child may replay completed Close history alongside its pending
		// attempt. Propagate only retryable attempt state here; completed child
		// diagnostics have their own durable channel and must not be promoted
		// into this handoff (or replayed after a successful retry).
		childDiagnostic := tableIteratorPendingCloseAttemptDiagnostic(child)
		childDiagnostic = removeTableIteratorCloseCause(childDiagnostic, err)
		stateErr = removeTableIteratorCloseCause(stateErr, err)
		return joinTableIteratorCloseErrors(err, childDiagnostic, stateErr)
	}
	*inner = nil
	completedErr := joinTableIteratorCloseErrors(
		removeTableIteratorRetryAttemptCause(err, priorPendingAttemptOnly),
		removeTableIteratorRetryAttemptCause(stateErr, priorPendingAttemptOnly),
	)
	completedErr = removeTableIteratorCleanupStateProbeError(completedErr)
	completedDiagnostic := tableIteratorCompletedCloseDiagnostic(child)
	completedDiagnostic = removeTableIteratorRetryAttemptCause(completedDiagnostic, priorPendingAttemptOnly)
	completedDiagnostic = removeTableIteratorCleanupStateProbeError(completedDiagnostic)
	completedErr = appendTableIteratorCloseError(completedErr, completedDiagnostic)
	completedErr = appendTableIteratorCloseError(completedErr, priorCompletedStableDiagnostic)
	*closeErr = removeTableIteratorRetryAttemptCause(*closeErr, priorPendingAttemptOnly)
	*closeErr = removeTableIteratorCleanupStateProbeError(*closeErr)
	*closeErr = appendTableIteratorCloseError(*closeErr, completedErr)
	// Apply recovered-child filtering in the shared close primitive, not
	// only in the nested-stats wrapper. Join and several other owners close
	// children through this path directly. A child may keep its recovered
	// diagnostic for direct callers, but once it is detached that historical
	// attempt must not become a permanent parent Close diagnostic.
	if recovered, ok := child.(interface{ tableIteratorRecoveredReservationCloseDiagnostic() error }); ok {
		if diagnostic := recovered.tableIteratorRecoveredReservationCloseDiagnostic(); diagnostic != nil {
			*closeErr = removeTableIteratorRetryAttemptCause(*closeErr, diagnostic)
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
				*closeErr = removeTableIteratorRetryAttemptCause(*closeErr, diagnostic)
				attemptErr = removeTableIteratorCloseCause(attemptErr, diagnostic)
			}
		}
		// A wrapper's Close result can replay its terminal Next error together
		// with the independent cleanup failure. The parent has already
		// snapshotted the child's stable terminal cause at its finish boundary;
		// never cache that read cause as part of the parent's CloseError.
		stableTerminalErr := tableIteratorStableTerminalError(child)
		*closeErr = removeTableIteratorCloseCause(*closeErr, stableTerminalErr)
		// The detached child's Close result can replay the same terminal Next
		// cause alongside a cleanup failure. The parent already exposed that
		// operation error through Next; do not let it turn a successful explicit
		// cleanup retry into a second failure. Keep independent Close causes.
		attemptErr = removeTableIteratorCloseCause(attemptErr, stableTerminalErr)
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
	inner TableRowIterator
	// lastInnerNextType and lastInnerNextErr retain the immediate child failure
	// before terminal cleanup detaches inner. They support precise diagnostics
	// for composed lazy iterators without changing the public error contract.
	lastInnerNextType string
	lastInnerNextErr  error
	// semanticLocalGroupAtNext snapshots the semantic owner before a fused child
	// can detach its transparent chain while unwinding a terminal Next failure.
	semanticLocalGroupAtNext *localGroupStreamingIterator
	// semanticLocalGroupAtTerminal preserves the owner discovered before a
	// child Next that terminalized and detached its own iterator chain. Parent
	// transparent wrappers may need that owner after this validator finishes.
	semanticLocalGroupAtTerminal *localGroupStreamingIterator
	columns                      []TableColumn
	columnIndexes                map[string]int
	indexReservation             *retainedByteReservation
	indexReleaseErr              error
	normalizeRows                bool
	index                        int
	closed                       bool
	// closeInProgress distinguishes a validator currently inside Close from
	// one left closed with a retained child after a failed explicit Close.
	// The former is an active ownership boundary; the latter must be retryable.
	closeInProgress        bool
	closeAttemptedFromNext bool
	closeErr               error
	// completedCloseHandoffErr remembers a probe-panic handoff after the
	// child has recovered. The descendant may retain the same aggregate in
	// its completed cache, but that cache entry still belongs to the failed
	// boundary and must not be promoted as durable history.
	completedCloseHandoffErr error
	terminalErr              error
	// terminalErr remains available to closed Next and parent terminal-state
	// inspection, but Close must not replay a terminal failure already returned
	// by Next after it has published the separate cleanup handoff.
	terminalErrReportedToClose        bool
	completedCloseOnlyReportedToClose bool
	pendingChildErr                   error
	closedResultErr                   error
	closedResultFromClose             bool
	closedResultIgnoresContext        bool
	// skipChildCloseOnce defers cleanup when the child already attempted
	// Close while terminalizing its own Next error. The parent retains child
	// ownership and retries it on a later demand.
	skipChildCloseOnce bool
	// fusedCloseHandoffPublished records that the public validator has already
	// surfaced an immediate fused owner's Next-owned cleanup attempt. The
	// fused marker remains intact until the next explicit Close advances it.
	fusedCloseHandoffPublished bool
	// localGroupCloseHistoryMustReplay survives detaching the child after a
	// Next-owned EOF Close. The first Close may publish the LocalGroup's
	// completed diagnostic and detach it; later explicit Close calls must
	// still know that this history is intentionally replayable.
	localGroupCloseHistoryMustReplay bool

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
	pendingRowReservation   *retainedByteReservation
	publishedRowReservation *retainedByteReservation
	// returnedRowReservation tracks the most recently published public row.
	// A same-context advance refunds it; a context switch or Close detaches it
	// to the caller that received the row.
	returnedRowReservation *retainedByteReservation
	pendingRowReleaseErr   error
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
	// Semantic owners publish and consume their own retry boundary. Copying
	// that provenance into this validator creates two sequential skip markers:
	// the public Close first consumes the validator marker, then a later Close
	// consumes the semantic owner's marker, delaying the actual source retry
	// by one caller attempt. Leave the handoff with its authoritative owner.
	switch it.inner.(type) {
	case *filterThenProjectDistinctTableIterator, *filterProjectDistinctTableIterator:
		// Fused Distinct is the semantic owner of its published retry
		// boundary. Do not mirror its skip marker on this validator: the
		// validator's first explicit Close clears descendant Next-close
		// provenance before delegation, allowing that one caller boundary to
		// reach LocalGroup instead of being consumed once per wrapper layer.
		return
	case *localGroupStreamingIterator:
		// LocalGroup owns the source retry boundary and must remain the sole
		// publisher while this Next stack unwinds.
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
	// retryable cleanup diagnostic here, but never copy an operation error
	// that finish has already published through terminalErr into the pending
	// Close channel. Otherwise the first Next returns the read failure and a
	// later Close retry incorrectly reports that same failure again as if it
	// were unfinished cleanup.
	it.pendingChildErr = stateErr
	if it.pendingChildErr == nil && err != nil {
		operationErr := it.terminalErr
		if operationErr == nil {
			operationErr = tableIteratorStableTerminalError(it.inner)
		}
		it.pendingChildErr = removeTableIteratorCloseCause(err, operationErr)
	}
	if it.pendingChildErr == nil && pending {
		// A pending child with no independent Close diagnostic still needs
		// a visible handoff. This also covers a terminal Next failure whose
		// operation cause was correctly removed from the cleanup channel.
		it.pendingChildErr = tableIteratorDeferredCleanupError{}
	}
}

func (it *validatingTableIterator) finish(err error) (result error) {
	// Several ownership-handoff branches return before the common Close-result
	// aggregation below. Once this validator has closed, every terminal result
	// must nevertheless be replayed verbatim: reconstructing it from terminalErr
	// loses wrappers and can change the error identity on the second Next.
	defer func() {
		if result != nil && it.closed {
			it.closedResultErr = result
			it.closedResultFromClose = false
		}
	}()
	// Cleanup-only errors describe an unfinished Close attempt, not a
	// terminal source-read failure. Persisting one in terminalErr makes every
	// later Close replay the first transient diagnostic even after the child
	// has completed cleanup, preventing an EOF retry from reaching clean EOF.
	var cleanupOnlyErr joinCleanupOnlyError
	cleanupOnly := errors.As(err, &cleanupOnlyErr)
	// LocalGroup can surface a completed EOF Close diagnostic through a
	// cleanup-only wrapper as well as a plain terminal error. Capture its
	// semantic replay ownership before any Close boundary consumes the
	// one-shot descendant marker.
	semanticLocalGroupAtFinish := it.semanticLocalGroupAtNext
	it.semanticLocalGroupAtNext = nil
	if semanticLocalGroupAtFinish == nil {
		semanticLocalGroupAtFinish = tableIteratorLocalGroupFromTransparentChain(it.inner)
	}
	if semanticLocalGroupAtFinish == nil {
		semanticLocalGroupAtFinish, _ = tableIteratorLocalGroupFromDeferredPipeline(it.inner)
	}
	// Persist the final resolved owner, not only the pre-Next snapshot. A
	// nested fused iterator can become discoverable only after its terminal
	// Next has published the detach/cleanup state; parents still need this
	// semantic owner after the nested validator finishes.
	if semanticLocalGroupAtFinish != nil {
		it.semanticLocalGroupAtTerminal = semanticLocalGroupAtFinish
	}
	completedCloseAtFinish := tableIteratorCompletedCloseDiagnostic(it.inner)
	cleanupPendingAtFinish, cleanupStateErrAtFinish := tableIteratorCleanupPendingSafely(it.inner)
	// Some transparent wrappers detach their semantic child while returning
	// a joined Next+Close error. The completed diagnostic may then contain the
	// whole aggregate, so it is not safe to use that snapshot as a Close-only
	// discriminator. Recover the operation cause from the exact child Next
	// result by subtracting only independently exposed pending Close channels.
	stableOperationAtFinish := tableIteratorStableTerminalError(it.inner)
	if stableOperationAtFinish == nil && it.lastInnerNextErr != nil {
		knownPendingClose := joinTableIteratorCloseErrors(
			tableIteratorPendingCloseDiagnostic(it.inner),
			tableIteratorPendingCloseAttemptDiagnostic(it.inner),
		)
		// A semantic LocalGroup can complete its source Close during Next and
		// publish that diagnostic through its completed-history channel. The
		// immediate fused adapter may return only that Close error, so exclude
		// the semantic owner's completed Close snapshot before treating the
		// exact child Next result as an operation failure. The LocalGroup
		// terminal channel below remains the authority for recovering a
		// genuinely independent read failure from a joined operation+Close
		// result.
		if group := semanticLocalGroupAtFinish; group != nil {
			knownPendingClose = joinTableIteratorCloseErrors(
				knownPendingClose,
				group.closeErr,
				group.completedChildCloseErr,
				group.completedEqualityCloseErr,
				tableIteratorCompletedCloseDiagnostic(group.inner),
				tableIteratorPendingCloseDiagnostic(group),
				tableIteratorPendingCloseDiagnostic(group.inner),
				tableIteratorPendingCloseAttemptDiagnostic(group.inner),
			)
		}
		stableOperationAtFinish = removeTableIteratorCloseCause(
			it.lastInnerNextErr, knownPendingClose,
		)
		// The immediate child may expose only a synthetic cleanup handoff,
		// while a semantic LocalGroup owner retains the actual source/read
		// failure. Do not mistake that marker for a stable operation cause:
		// doing so suppresses the semantic-owner fallback below.
		if isOnlyTableIteratorCleanupHandoffError(stableOperationAtFinish) {
			stableOperationAtFinish = nil
		}
	}
	// A fused Group -> Filter -> Project -> Distinct iterator can expose only
	// a synthetic cleanup-only result through its immediate Next call while
	// the semantic LocalGroup still owns the original source-read failure and
	// its independent Close diagnostic. Resolve both channels before
	// classifying the result as cleanup-only. The operation channel may already
	// be available from a transparent child, so cleanup collection must not be
	// nested under the "operation cause is missing" fallback.
	var semanticCleanupAtFinish error
	if group := semanticLocalGroupAtFinish; group != nil {
		if stableOperationAtFinish == nil {
			stableOperationAtFinish = tableIteratorStableTerminalError(group.inner)
		}
		groupCleanupErr := joinTableIteratorCloseErrors(
			group.closeErr,
			group.completedChildCloseErr,
			group.completedEqualityCloseErr,
			tableIteratorCompletedCloseDiagnostic(group.inner),
			tableIteratorPendingCloseDiagnostic(group),
			tableIteratorPendingCloseDiagnostic(group.inner),
			tableIteratorPendingCloseAttemptDiagnostic(group.inner),
		)
		// A nested validator can expose the semantic LocalGroup's completed
		// source-Close diagnostic through its stable-terminal accessor. Strip
		// that independently-owned cleanup cause before publishing terminalErr;
		// a pure Close result must leave the operation channel empty.
		if stableOperationAtFinish != nil {
			stableOperationAtFinish = removeTableIteratorCloseCause(
				stableOperationAtFinish, groupCleanupErr,
			)
		}
		if stableOperationAtFinish == nil {
			stableOperationAtFinish = removeTableIteratorCloseCause(
				group.terminalErr, groupCleanupErr,
			)
		}
		// LocalGroup.terminalErr may be a joined operation+Close result.
		// Keep the operation cause out of the cleanup channel, but retain
		// the concrete Close diagnostic even when a transparent child already
		// supplied the stable operation cause above.
		semanticCleanupAtFinish = removeTableIteratorCloseCause(
			groupCleanupErr, stableOperationAtFinish,
		)
	}
	if cleanupOnly && stableOperationAtFinish != nil {
		// Preserve the semantic operation and concrete cleanup channels on
		// the public Next result. The cleanup-only marker remains available
		// to Close/retry bookkeeping, while neither diagnostic is lost behind
		// the fused iterator's generic retained-resource marker.
		err = appendTableIteratorCloseError(err, stableOperationAtFinish)
		err = appendTableIteratorCloseError(err, semanticCleanupAtFinish)
		cleanupOnly = false
	}
	if completedCloseAtFinish != nil &&
		removeTableIteratorCloseCause(err, completedCloseAtFinish) == nil &&
		hasLocalGroupNextCloseHandoff(it.inner) &&
		!cleanupPendingAtFinish && cleanupStateErrAtFinish == nil {
		// A completed-diagnostic accessor can expose a failed Close attempt
		// while the LocalGroup still owns retryable cleanup. Only settled
		// cleanup is durable EOF history that should be replayed by explicit
		// Close; pending attempts must remain on the retry handoff channel.
		it.localGroupCloseHistoryMustReplay = true
	}
	if cleanupOnly && completedCloseAtFinish != nil &&
		stableOperationAtFinish == nil &&
		semanticLocalGroupAtFinish == nil &&
		removeTableIteratorCloseCause(err, completedCloseAtFinish) == nil &&
		!hasLocalGroupNextCloseHandoff(it.inner) {
		// Join can wrap a completed FillUp source-Close result as a
		// cleanup-only EOF signal. The Close diagnostic has already crossed
		// this public Next boundary; remember that narrow case so explicit
		// Close does not replay the same completed event.
		it.terminalErr = completedCloseAtFinish
		it.terminalErrReportedToClose = true
		it.completedCloseOnlyReportedToClose = true
	}
	if !cleanupOnly {
		// The child may have already combined its terminal read failure with
		// an independent Close failure. Snapshot the innermost stable read
		// cause before this validator closes/detaches the child; otherwise
		// stats later mistake the joined aggregate for the terminal cause and
		// strip the real cleanup error from CloseError.
		it.terminalErr = stableOperationAtFinish
		// LocalGroup deliberately owns a replayable source-Close diagnostic
		// when a terminal probe/read failure and source cleanup failure are
		// published together. Some fused/deferred chains expose the combined
		// result through Next but detach before the ordinary completed-Close
		// accessor can recover the leaf. Split the stable operation cause now
		// and retain the independent remainder in this validator's Close
		// channel before any child Close can detach the semantic owner.
		localGroupHandoffAtFinish := hasLocalGroupNextCloseHandoff(it.inner)
		semanticLocalGroup := semanticLocalGroupAtFinish
		if semanticLocalGroup == nil {
			semanticLocalGroup = tableIteratorLocalGroupFromTransparentChain(it.inner)
		}
		if semanticLocalGroup == nil {
			semanticLocalGroup, _ = tableIteratorLocalGroupFromDeferredPipeline(it.inner)
		}
		if semanticLocalGroup != nil {
			localGroupHandoffAtFinish = localGroupHandoffAtFinish ||
				hasLocalGroupNextCloseHandoff(semanticLocalGroup)
			// Capture semantic-owner diagnostics before the common Close path
			// can detach its deferred/validating chain. The concrete probe
			// Close cause may remain on a nested Join even when LocalGroup's
			// own closeErr contains only a generic pending marker.
			semanticCleanupErr := joinTableIteratorCloseErrors(
				semanticLocalGroup.closeErr,
				semanticLocalGroup.completedChildCloseErr,
				semanticLocalGroup.completedEqualityCloseErr,
				tableIteratorCompletedCloseDiagnostic(semanticLocalGroup.inner),
				tableIteratorPendingCloseDiagnostic(semanticLocalGroup.inner),
			)
			// terminalErr may itself be a joined operation+Close aggregate.
			// Keep the operation cause and cleanup diagnostics separate even
			// when this wrapper has not yet captured a stable operation cause.
			semanticOperationErr := it.terminalErr
			if semanticOperationErr == nil {
				semanticOperationErr = tableIteratorStableTerminalError(semanticLocalGroup.inner)
			}
			if semanticOperationErr == nil {
				semanticOperationErr = removeTableIteratorCloseCause(
					semanticLocalGroup.terminalErr, semanticCleanupErr,
				)
			}
			if it.terminalErr == nil {
				it.terminalErr = semanticOperationErr
			}
			semanticCleanupErr = removeTableIteratorCloseCause(
				semanticCleanupErr, semanticOperationErr,
			)
			if semanticCleanupErr != nil {
				// A diagnostic captured while the semantic owner still reports
				// pending cleanup belongs to this retry attempt, not durable
				// completed-Close history. Keeping it in closeErr would replay
				// the first failed source Close even after a later Close succeeds.
				if cleanupPendingAtFinish || cleanupStateErrAtFinish != nil {
					it.pendingChildErr = appendTableIteratorCloseError(
						it.pendingChildErr, semanticCleanupErr,
					)
				} else {
					it.closeErr = appendTableIteratorCloseError(
						it.closeErr, semanticCleanupErr,
					)
				}
				it.terminalErrReportedToClose = true
			}
		}
		if localGroupHandoffAtFinish && it.terminalErr != nil {
			independentCloseErr := removeTableIteratorCloseCause(err, it.terminalErr)
			if independentCloseErr != nil {
				it.closeErr = appendTableIteratorCloseError(it.closeErr, independentCloseErr)
				it.terminalErrReportedToClose = true
			}
		}
		completedChildClose := tableIteratorCompletedCloseDiagnostic(it.inner)
		// A composed operator may retain its stable read failure in the
		// completed-diagnostic view alongside the independent source Close
		// failure. Remove only that stable operation cause before deciding
		// whether Next consisted solely of a completed Close event; otherwise
		// a read+Close aggregate is incorrectly classified as Close-only and
		// explicit Close later suppresses the independent cleanup cause.
		stableTerminalForCloseClassification := it.terminalErr
		if stableTerminalForCloseClassification == nil {
			stableTerminalForCloseClassification = tableIteratorStableTerminalError(it.inner)
		}
		completedChildClose = removeTableIteratorCloseCause(
			completedChildClose, stableTerminalForCloseClassification,
		)
		// A composed operator can expose the same completed Close event through
		// both its stable-terminal channel and its completed-Close channel. The
		// presence of a stable terminal cause must not make that already-published
		// Close diagnostic eligible for replay by a later explicit Close.
		// The Next result may add a contextual operation prefix around the
		// child's completed Close diagnostic (for example, FillUp's iterator
		// close context). Treat that as the same completed event only when
		// removing the completed child cause leaves no independent diagnostic.
		// This is narrower than errors.Is and preserves genuine joined cleanup
		// failures beside the already-published source Close error.
		// LastN intentionally reports a completed source Close failure from
		// its EOF Next result and also retains that failure for explicit Close.
		// Do not mark that diagnostic as already consumed by Next: callers
		// must be able to replay it from Close and execution stats.
		_, lastNRetainsCloseDiagnostic := it.inner.(*lastNTableIterator)
		_, streamJoinRetainsCloseDiagnostic := it.inner.(*streamJoinIterator)
		errWithoutStableTerminal := removeTableIteratorCloseCause(err, stableTerminalForCloseClassification)
		completedCloseIsLastNCloseOnly := lastNRetainsCloseDiagnostic &&
			completedChildClose != nil &&
			removeTableIteratorCloseCause(errWithoutStableTerminal, completedChildClose) == nil
		// A transparent operator may have already detached its child
		// after a failed Next. In that case its completed-history accessor can
		// be empty even though the pending-close channel still exposes the
		// independent source Close failure. Classify the Next result as a
		// completed-Close-only event only after subtracting every known cleanup
		// cause; a remaining read failure means Close must keep the cleanup
		// diagnostic independently observable.
		knownChildCloseCauses := joinTableIteratorCloseErrors(
			completedChildClose,
			tableIteratorPendingCloseDiagnostic(it.inner),
			tableIteratorPendingCloseAttemptDiagnostic(it.inner),
		)
		streamJoinFillUpCloseAlreadyPublished := false
		if join, ok := it.inner.(*streamJoinIterator); ok {
			streamJoinFillUpCloseAlreadyPublished = join.completedFillUpCloseReported
			// FillUp may be nested behind another validating/deferred wrapper, so
			// the Join-specific marker is not always propagated to this validator.
			// Recognize the completed pure-Close result from the Join's durable
			// snapshots instead: Next, Join.closedResultErr, and Join.closeErr must
			// all describe the same complete diagnostic, with no operation error
			// or remaining cleanup owner. This avoids replaying a finished leaf
			// Close failure while preserving independent terminal/pending errors.
			if !streamJoinFillUpCloseAlreadyPublished &&
				join.terminalErr == nil && join.terminalResultErr == nil &&
				join.closeErr != nil &&
				sameTableIteratorCloseCauses(err, join.closeErr) &&
				sameTableIteratorCloseCauses(join.closedResultErr, join.closeErr) &&
				!cleanupPendingAtFinish && cleanupStateErrAtFinish == nil {
				streamJoinFillUpCloseAlreadyPublished = true
				// The Join owns the completed probe-Close history. Publish the
				// consumed state on that owner too, so its subsequent explicit
				// Close can retire the exact diagnostic already returned by Next.
				join.completedFillUpCloseReported = true
			}
		}
		completedCloseAlreadyPublished := completedChildClose != nil &&
			stableTerminalForCloseClassification == nil &&
			removeTableIteratorCloseCause(errWithoutStableTerminal, knownChildCloseCauses) == nil &&
			!lastNRetainsCloseDiagnostic && (!streamJoinRetainsCloseDiagnostic || streamJoinFillUpCloseAlreadyPublished)
		// FillUp intentionally hides its completed Close diagnostic from the
		// generic completed-history accessor after storing it in terminalErr.
		// Recognize that same close-only terminal result here so the public
		// validator does not replay it from Close after Next already reported it.
		fillUpCompletedCloseAlreadyPublished := false
		if fillUp, ok := it.inner.(*fillUpTableIterator); ok && fillUp.terminalErr != nil && fillUp.closeErr != nil {
			fillUpCompletedCloseAlreadyPublished =
				removeTableIteratorCloseCause(err, fillUp.closeErr) == nil
		}
		completedCloseAlreadyPublished = completedCloseAlreadyPublished || fillUpCompletedCloseAlreadyPublished
		if fillUpCompletedCloseAlreadyPublished {
			// FillUp's pure completed source-Close result has already crossed
			// Next. Unlike semantic owners that intentionally replay EOF Close
			// history, this direct FillUp handoff is consumed at this validator
			// boundary and must not re-enter Join's completed-child history.
			it.completedCloseOnlyReportedToClose = true
		}
		if completedCloseAlreadyPublished {
			// LocalGroup deliberately keeps a completed EOF source-Close
			// diagnostic replayable after Next has published it. Capture that
			// semantic ownership before an outer Close can detach the child;
			// the later Close call may no longer be able to rediscover the
			// LocalGroup handoff through its inner iterator.
			localGroupHandoffAtFinish := hasLocalGroupNextCloseHandoff(it.inner)
			localGroupHistoryMustReplay := localGroupHandoffAtFinish &&
				!cleanupPendingAtFinish && cleanupStateErrAtFinish == nil
			if localGroupHistoryMustReplay {
				it.localGroupCloseHistoryMustReplay = true
			} else if !localGroupHandoffAtFinish {
				// The Next result consists solely of an already-completed child
				// Close diagnostic. This remains true through transparent
				// operators such as Filter; suppress replay at the public
				// validator regardless of the immediate child type. A pending
				// LocalGroup handoff is neither durable replay history nor a
				// completed event: leave both flags clear so explicit Close can
				// advance its retry boundary.
				it.completedCloseOnlyReportedToClose = true
			}
			if it.terminalErr == nil {
				stableTerminal := tableIteratorStableTerminalError(it.inner)
				if stableTerminal != nil && (localGroupHistoryMustReplay || it.terminalErrReportedToClose) {
					it.terminalErr = stableTerminal
				} else if !localGroupHistoryMustReplay {
					// A completed Close diagnostic owned by a semantic LocalGroup
					// remains cleanup history even when its one-shot Next handoff
					// marker was consumed by a transparent/fused wrapper. The
					// semantic owner is retained separately for Close reconciliation;
					// do not promote its Close-only result into terminalErr.
					if semanticLocalGroupAtFinish != nil {
						it.closeErr = appendTableIteratorCloseError(it.closeErr, completedChildClose)
					} else {
						it.terminalErr = err
					}
				}
			}
			it.terminalErrReportedToClose = true
		} else if !completedCloseIsLastNCloseOnly && it.terminalErr == nil {
			// Preserve any independent read/validation cause even when a child
			// has already attempted Close while unwinding Next. In that case the
			// aggregate may contain both the operation failure and the child's
			// cleanup diagnostic; subtract only the independently identified
			// cleanup causes before assigning the stable terminal channel.
			closeCauses := joinTableIteratorCloseErrors(
				completedChildClose,
				tableIteratorPendingCloseDiagnostic(it.inner),
				tableIteratorPendingCloseAttemptDiagnostic(it.inner),
			)
			readErr := removeTableIteratorCloseCause(err, closeCauses)
			if readErr != nil {
				it.terminalErr = readErr
				// A failure returned by the child Next has already crossed the
				// caller boundary. A validation/normalization failure created by
				// this validator is different: retain it for explicit Close as
				// part of the validator's terminal diagnostic.
				it.terminalErrReportedToClose = it.lastInnerNextErr != nil
			} else if !hasTableIteratorCloseAttempted(it.inner) {
				// A pure Close diagnostic with no known attempt provenance is
				// retained as a terminal fallback. With positive provenance it
				// remains exclusively in the cleanup channel.
				it.terminalErr = err
			}
		}
	}
	// EOF is not a close boundary while the child still has committed output.
	// Keep the validator and child attached so the next demand can publish the
	// tail row; a cleanup-only EOF signal must never discard that output.
	if err == nil && tableIteratorHasPendingOutput(it.inner) {
		return joinCleanupOnlyError{err: ErrTableRetainedResourceCleanup}
	}
	// If cleanup is pending but the child exposes no authoritative
	// Close-attempt provenance, preserve it for the caller's explicit Close.
	// Unknown provenance is not proof that this EOF unwind may safely issue
	// another Close: a child can already have attempted cleanup without
	// implementing the optional marker. An explicit negative marker, in
	// contrast, lets the normal path perform the first Close below.
	if err == nil {
		// Only an explicit cleanup-state implementation can prove that the
		// child still owns resources here. The conservative fallback for an
		// iterator without that optional contract is "unknown", not evidence
		// that EOF cleanup has already been attempted; let the normal Close
		// path perform its first attempt in that case.
		cleanup, hasCleanupState := it.inner.(tableIteratorCleanupState)
		if hasCleanupState && cleanup != nil {
			pending, stateErr := tableIteratorCleanupPendingSafely(it.inner)
			_, knownAttempt := tableIteratorCloseAttemptState(it.inner)
			if (pending || stateErr != nil) && !knownAttempt {
				it.pendingChildErr = appendTableIteratorCloseError(it.pendingChildErr, stateErr)
				if it.pendingChildErr == nil {
					it.pendingChildErr = tableIteratorDeferredCleanupError{}
				}
				return joinCleanupOnlyError{err: it.pendingChildErr}
			}
		}
	}
	// A fused Distinct child can already own the Next-triggered retry
	// boundary. When its semantic descendant is LocalGroup, the source may
	// have attempted Close while returning an independent read failure. That
	// failure is not necessarily wrapped as cleanup-only, so the generic
	// deferred-diagnostic probe below can miss the handoff. Preserve the
	// descendant's attempt for the caller's explicit Close instead of
	// traversing the fused Close chain again during this same Next unwind.
	if err != nil {
		var fusedInner TableRowIterator
		switch child := it.inner.(type) {
		case *filterThenProjectDistinctTableIterator:
			fusedInner = child.inner
		case *filterProjectDistinctTableIterator:
			fusedInner = child.inner
		}
		if fusedInner != nil && hasLocalGroupNextCloseHandoff(fusedInner) {
			pending, stateErr := tableIteratorCleanupPendingSafely(fusedInner)
			if pending || stateErr != nil {
				it.skipChildCloseOnce = true
				it.closeAttemptedFromNext = true
				it.pendingChildErr = appendTableIteratorCloseError(
					it.pendingChildErr,
					tableIteratorPendingCloseDiagnostic(fusedInner),
				)
				it.pendingChildErr = appendTableIteratorCloseError(it.pendingChildErr, stateErr)
				if it.pendingChildErr == nil {
					it.pendingChildErr = tableIteratorDeferredCleanupError{}
				}
				// The fused/deferred adapter may expose only a generic pending
				// marker while LocalGroup retains the operation and source-Close
				// causes in its semantic channels. Publish those causes at this
				// boundary instead of allowing the marker to replace the actual
				// read failure and independent cleanup diagnostic.
				semanticOperationErr := tableIteratorStableTerminalError(fusedInner)
				semanticCloseErr := tableIteratorPendingCloseDiagnostic(fusedInner)
				if group, ok := tableIteratorLocalGroupFromDeferredPipeline(fusedInner); ok {
					// LocalGroup.terminalErr can be a published Next+Close
					// aggregate, not an operation-only cause. The stable child
					// channel above already identifies the read failure in this
					// pipeline; subtract every independently retained cleanup
					// channel from the LocalGroup aggregate before merging it.
					// Otherwise removing semanticOperationErr from semanticCloseErr
					// below also removes the concrete source Close failure, and
					// the first explicit Close falls back to a generic pending marker.
					groupCleanupErr := joinTableIteratorCloseErrors(
						group.closeErr, group.completedChildCloseErr,
						group.completedEqualityCloseErr,
						tableIteratorPendingCloseDiagnostic(group),
						tableIteratorCompletedCloseDiagnostic(group.inner),
					)
					groupOperationErr := removeTableIteratorCloseCause(group.terminalErr, groupCleanupErr)
					semanticOperationErr = appendTableIteratorCloseError(semanticOperationErr, groupOperationErr)
					semanticCloseErr = joinTableIteratorCloseErrors(semanticCloseErr, groupCleanupErr)
				}
				if semanticOperationErr != nil && it.terminalErr == nil {
					it.terminalErr = semanticOperationErr
					// The fused handoff result below publishes this stable
					// operation cause together with the independent cleanup
					// diagnostic. The later explicit Close must retry cleanup,
					// not replay the already-returned source read failure.
					it.terminalErrReportedToClose = true
				}
				// The public Next result already exposes this cleanup cause. Keep
				// it in the validator's independent Close channel as well: the
				// fused owner may detach during the same unwind, leaving explicit
				// Close with no child from which to reconstruct the diagnostic.
				semanticCloseErr = removeTableIteratorCloseCause(semanticCloseErr, semanticOperationErr)
				it.closeErr = appendTableIteratorCloseError(it.closeErr, semanticCloseErr)
				// The fused/deferred Next result may already contain the semantic
				// operation and cleanup causes. Re-adding those snapshots with
				// errors.Join duplicates the source read and Close failures (often
				// once per transparent wrapper). Merge them through the iterator
				// diagnostic normalizer so independent causes survive exactly once.
				publishedErr := err
				publishedErr = appendTableIteratorCloseError(publishedErr, semanticOperationErr)
				publishedErr = appendTableIteratorCloseError(publishedErr, semanticCloseErr)
				publishedErr = appendTableIteratorCloseError(publishedErr, it.pendingChildErr)
				return publishedErr
			}
		}
	}
	// A fused Distinct child can already own the Next-triggered retry
	// boundary. Do not call its Close again from this validator's finish:
	// that would consume the fused handoff inside the same Next stack and
	// either hide the concrete attempt error or advance the source twice.
	if deferredErr := tableIteratorDeferredCleanupDiagnostic(it.inner); deferredErr != nil {
		stableErr := tableIteratorStableTerminalError(it.inner)
		it.terminalErr = stableErr
		it.pendingChildErr = appendTableIteratorCloseError(it.pendingChildErr, deferredErr)
		it.closeAttemptedFromNext = true
		// A terminal Next failure still needs this validator's caller-visible
		// handoff: the first explicit Close publishes the cleanup attempt made
		// while Next unwound, and the following Close performs its retry.
		// Cleanup-only EOF normally belongs to the fused owner; mirror its
		// boundary when a nested validator is reachable through transparent
		// deferred adapters, because that validator has its own Close boundary.
		publishOuterHandoff := !cleanupOnly
		if cleanupOnly {
			switch child := it.inner.(type) {
			case *filterThenProjectDistinctTableIterator:
				publishOuterHandoff = tableIteratorNestedValidatingChild(child.inner) != nil
			case *filterProjectDistinctTableIterator:
				publishOuterHandoff = tableIteratorNestedValidatingChild(child.inner) != nil
			}
		}
		it.skipChildCloseOnce = publishOuterHandoff
		if err != nil {
			// The child can expose only a synthetic cleanup handoff through Next
			// while its semantic owner still retains the independent terminal
			// read cause. finish has already captured that cause in terminalErr;
			// publish it alongside the cleanup diagnostic instead of returning
			// the cleanup-only wrapper and silently dropping the operation error.
			// Mark it as reported so the subsequent explicit Close retries only
			// cleanup and does not replay the source read failure.
			publishedErr := appendTableIteratorCloseError(nil, err)
			publishedErr = appendTableIteratorCloseError(publishedErr, stableErr)
			publishedErr = appendTableIteratorCloseError(publishedErr, deferredErr)
			if stableErr != nil {
				it.terminalErrReportedToClose = true
			}
			return publishedErr
		}
		return joinCleanupOnlyError{err: deferredErr}
	}
	// A nested validator may have already published a synthetic EOF
	// handoff while retaining its leaf. Advance that distinct owner boundary
	// before considering the child's optional Close-attempt provenance: the
	// nested validator's skip marker makes provenance positive, but must not
	// prevent the parent EOF boundary from reaching the leaf retry sequence.
	if err == nil {
		if nested, ok := it.inner.(*validatingTableIterator); ok && nested.pendingChildErr != nil {
			// A nested validator may retain a concrete Close failure rather
			// than the synthetic deferred marker. Both represent an already
			// attempted child cleanup boundary; if ownership is still pending,
			// this parent is the next distinct owner and must advance it now.
			pending, stateErr := tableIteratorCleanupPendingSafely(nested)
			if pending || stateErr != nil {
				diagnostic := nested.pendingChildErr
				// The nested validator has already attempted Close while its
				// own Next was unwinding. That attempt is the current EOF
				// boundary; retrying it here would spend the caller's first
				// explicit Close inside the parent Next stack. Preserve the
				// concrete diagnostic and leave the nested owner attached so
				// the next caller-driven Close can advance exactly one retry.
				if hasTableIteratorCloseAttempted(nested) {
					return joinCleanupOnlyError{err: errors.Join(diagnostic, stateErr)}
				}
				nested.skipChildCloseOnce = false
				nested.closeAttemptedFromNext = false
				if cleanupErr := retryTableIteratorEOFCleanup(nested, diagnostic); cleanupErr != nil {
					return joinCleanupOnlyError{err: cleanupErr}
				}
				if pending, stateErr = tableIteratorCleanupPendingSafely(nested); stateErr != nil || pending {
					return joinCleanupOnlyError{err: errors.Join(diagnostic, stateErr)}
				}
				it.inner = nil
				it.pendingChildErr = nil
				it.skipChildCloseOnce = false
				return nil
			}
		}
	}
	// Cleanup-only EOF is distinct from a first clean-EOF Close attempt.
	// Here the child has already returned a cleanup-only result, so positive
	// Next-triggered Close provenance can preserve its caller-visible retry
	// boundary. Without that provenance, nested owners may be advanced below.
	// A nested validating iterator may already have attempted its child's
	// Close and retained it for retry. For cleanup-only EOF, resolve that
	// distinct nested owner before publishing a new deferral on this parent.
	// Arming the parent first can make its subsequent Close consume a skip
	// marker while the nested leaf has never received a retry attempt.
	if cleanupOnly {
		// A nested validating child is a distinct cleanup owner. Advance that
		// owner's retry boundary before deciding whether a pure synthetic
		// marker should be handed to the public caller. Returning the marker
		// first strands the leaf behind the nested validator: neither validator
		// has a caller-visible Close boundary that can reach it during EOF.
		if nested, nestedValidator := it.inner.(*validatingTableIterator); nestedValidator {
			// A retained-resource sentinel means the child Close returned nil
			// while ownership remained pending. Preserve that diagnostic for
			// the caller's explicit EOF retry instead of draining it in this
			// same Next stack. Concrete Close failures remain eligible for
			// bounded nested EOF retries.
			if errors.Is(err, ErrTableRetainedResourceCleanup) &&
				hasTableIteratorCloseAttempted(nested) {
				// A nested owner that already attempted Close during this Next
				// demand has published a caller-visible retry boundary. Preserve
				// concrete failures and joined synthetic diagnostics for that
				// boundary. If no attempt provenance exists, the retained marker
				// is only a pending-state handoff: advance the nested owner now
				// rather than stranding its leaf behind two validators.
				it.deferChildCloseAfterAttempt(err)
				return err
			}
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
		// No nested validating owner can advance this cleanup boundary.
		// Preserve the ordinary one-shot deferral for wrappers whose child
		// already attempted Close during the same Next demand.
		it.deferChildCloseAfterAttempt(err)
		// A pure synthetic marker with no nested validator owner is an
		// intentional ownership handoff, not a failed Close result that this
		// Next stack may retry. Preserve it for the caller's explicit cleanup
		// boundary; only concrete retained-resource failures are drained here.
		if isOnlyTableIteratorDeferredCleanupError(err) || errors.Is(err, ErrTableRetainedResourceCleanup) {
			return err
		}
		// A synthetic deferred marker is an intentional ownership handoff,
		// not an instruction for this Next/finish stack to retry immediately.
		// Preserve it for the caller's explicit Close boundary. Only a
		// concrete cleanup failure is eligible for bounded EOF draining here.
		if cleanupErr := retryTableIteratorEOFCleanup(it, err); cleanupErr != nil {
			return joinCleanupOnlyError{err: cleanupErr}
		}
		return nil
	}
	// Non-cleanup terminal errors and ordinary EOF still need the validator's
	// normal Close path. Cleanup-only EOF is handled above so its retry
	// boundary remains distinct from this Next/finish stack.
	it.deferChildCloseAfterAttempt(err)
	// Mark this Close as part of Next before entering Close itself. This
	// prevents the explicit-retry path from clearing descendant handoff markers
	// while the current Next call is still unwinding.
	it.closeAttemptedFromNext = true
	// The outer validator can resolve a semantic LocalGroup through the fused
	// and deferred pipeline even when the nested validator that first failed
	// cannot. Carry Next-unwind provenance to that semantic owner while this
	// terminal Close traverses the adapter chain. Without it, a second
	// LocalGroup.Close reached from the same outer finish looks like an
	// independent caller Close and re-enters the already-closed child.
	previousGroupCloseCallFromNext := false
	if semanticLocalGroupAtFinish != nil {
		previousGroupCloseCallFromNext = semanticLocalGroupAtFinish.closeCallFromNext
		semanticLocalGroupAtFinish.closeCallFromNext = true
	}
	closeErr := it.Close()
	if semanticLocalGroupAtFinish != nil && semanticLocalGroupAtFinish.closeCallFromNext {
		// If an adapter deferred the semantic Close, do not leak Next
		// provenance into the next caller-issued Close. A LocalGroup that was
		// actually reached consumed the marker at its Close entry.
		semanticLocalGroupAtFinish.closeCallFromNext = previousGroupCloseCallFromNext
	}
	// Close consumes the marker at its entry, but this call is still part of
	// Next's terminalization. Publish the attempt provenance after Close returns
	// so an owning adapter does not issue a duplicate Close in the same demand.
	it.closeAttemptedFromNext = true
	// A fused Distinct child owns a separate one-shot EOF boundary. The
	// validator's Next-triggered Close above necessarily consumes the
	// validator's temporary skip marker; republish that outer boundary after
	// the Close returns so the caller's first explicit Close cannot bypass the
	// fused owner's still-pending handoff.
	if err == nil {
		switch child := it.inner.(type) {
		case *filterThenProjectDistinctTableIterator:
			if child.skipChildCloseOnce {
				it.skipChildCloseOnce = true
				if it.pendingChildErr == nil {
					it.pendingChildErr = tableIteratorDeferredCleanupError{}
				}
			}
		case *filterProjectDistinctTableIterator:
			if child.skipChildCloseOnce {
				it.skipChildCloseOnce = true
				if it.pendingChildErr == nil {
					it.pendingChildErr = tableIteratorDeferredCleanupError{}
				}
			}
		}
	}
	if closeErr == nil {
		if it.inner != nil && it.pendingChildErr != nil {
			diagnostic := joinTableIteratorCloseErrors(err, it.pendingChildErr)
			if cleanupOnly || err == nil {
				return joinCleanupOnlyError{err: diagnostic}
			}
			return diagnostic
		}
		// Closing a source after a terminal Next failure is cleanup, not a
		// replacement for the read result. In particular, a successful Close
		// must never turn a permanent source-read failure into successful EOF.
		// Cache the exact value published by this first terminal Next. Rebuilding
		// it from terminalErr on the next call can change both wrapper type and
		// identity (for example, Join initialization's contextual aggregate).
		if err != nil {
			it.closedResultErr = err
		}
		return err
	}
	// A failed Close that explicitly retains cleanup ownership is not a
	// terminal read failure. Preserve EOF and classify the result as a
	// cleanup-only handoff so the owner can advance a distinct retry boundary.
	pending, stateErr := tableIteratorCleanupPendingSafely(it)
	if err == nil && (pending || stateErr != nil) {
		// Close may report the same attempt-local cause through both its
		// returned error and pendingChildErr. Merge by cause identity rather
		// than errors.Join so EOF publication does not duplicate that cause.
		// Normalize the Close result itself before merging the other
		// attempt-local channels. A Close owner may already have returned a
		// joined aggregate containing the same leaf more than once; appending
		// pendingChildErr to that aggregate cannot remove duplicates already
		// present inside its left-hand side.
		diagnostic := appendTableIteratorCloseError(nil, closeErr)
		diagnostic = appendTableIteratorCloseError(diagnostic, stateErr)
		diagnostic = appendTableIteratorCloseError(diagnostic, it.pendingChildErr)
		if diagnostic == nil && pending {
			diagnostic = tableIteratorDeferredCleanupError{}
		}
		return joinCleanupOnlyError{err: diagnostic}
	}
	// Preserve independent terminal-read and Close failures. A composed
	// child Close can return an aggregate that already contains the terminal
	// Next cause; subtract that cause before joining at this validator boundary
	// so the first terminal result does not duplicate the operation failure.
	closeErr = removeTableIteratorCloseCause(closeErr, err)
	result = joinTableIteratorCloseErrors(err, closeErr)
	if result != nil {
		// Keep the exact first terminal result for repeated Next calls. Explicit
		// Close starts a fresh cleanup attempt and invalidates this snapshot.
		it.closedResultErr = result
	}
	return result
}

// Restored missing table iterator declarations from complete historical source.

func (it *validatingTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	return it.next(context, false, false, true)
}

// nextUnbudgeted is reserved for eager aggregation operators whose public
// output rows, rather than hidden source rows, consume the evaluation row
// budget. It retains the ordinary normalization and byte-accounting path.
func (it *validatingTableIterator) nextUnbudgeted(context *EvaluationContext) (Value, bool, error) {
	return it.next(context, false, false, false)
}

// nextDeferredEOF is used by structural Equality, which must advance both
// table cursors to EOF before invoking either cursor's user-owned Close.
// Otherwise the first EOF Close can cancel the shared host context and prevent
// the sibling cursor from proving equal length.

func (it *validatingTableIterator) nextDeferredEOF(context *EvaluationContext) (Value, bool, error) {
	return it.next(context, false, true, true)
}

// nextOwned is used only by parent iterators that consume a child row as
// temporary input. It keeps the row's reservation attached until the parent
// explicitly releases it after constructing its own output.

func (it *validatingTableIterator) nextOwned(context *EvaluationContext) (Value, bool, error) {
	return it.next(context, true, false, true)
}

func (it *validatingTableIterator) next(context *EvaluationContext, owned, deferEOF, chargeRow bool) (Value, bool, error) {
	// A public row is borrowed until the next non-canceled advance attempt
	// or Close. A same-context advance releases its previous row charge; a
	// context switch or Close detaches that charge to the original caller.
	if it.publishedRowReservation != nil {
		return Value{}, false, fmt.Errorf("previous owned table row reservation was not released")
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	if it.closed {
		closedContext := context
		if it.closedResultIgnoresContext {
			closedContext = nil
		}
		err, _ := tableIteratorClosedNextResult(closedContext, true, it.terminalErr, it.closeErr, it.pendingChildErr, errors.Join(it.indexReleaseErr, it.pendingRowReleaseErr), &it.closedResultErr)
		// Closed Next replays the stable diagnostic snapshot, but that
		// snapshot must retain its cleanup-only classification while this
		// validator still owns a child or local reservation. Materialize uses
		// the marker to distinguish a retryable EOF cleanup boundary from a
		// terminal read error; without it, a nested deferred child is closed
		// only once and its retry owner is stranded.
		if err != nil && it.terminalErr == nil {
			pending, stateErr := tableIteratorCleanupPendingSafely(it)
			cleanupCause := errors.Join(it.closeErr, it.pendingChildErr, it.indexReleaseErr, it.pendingRowReleaseErr)
			// A closed wrapper can retain an owned child solely to advance its
			// deferred Close boundary. The child's cleanup probe may already be
			// false (its leaf is closed), while pendingChildErr is still the
			// authoritative handoff diagnostic. Retained ownership plus that
			// diagnostic must remain cleanup-only; a detached child with only
			// historical CloseError must not be reclassified.
			retainedCleanupHandoff := it.inner != nil && errors.Is(err, ErrTableRetainedResourceCleanup)
			if (pending && errors.Is(cleanupCause, ErrTableRetainedResourceCleanup)) || retainedCleanupHandoff || stateErr != nil {
				return Value{}, false, joinCleanupOnlyError{err: errors.Join(err, stateErr)}
			}
		}
		return Value{}, false, err
	}
	// A failed normalization may leave a partially charged staging token.
	// Retry its rollback before attempting normalization again; never discard
	// the token when Release reports an accounting inconsistency.
	if it.pendingRowReservation != nil && !it.pendingRowNormalized {
		if err := it.pendingRowReservation.Release(); err != nil {
			it.pendingRowReleaseErr = fmt.Errorf("Table iterator normalization rollback: %w", err)
			return Value{}, false, it.pendingRowReleaseErr
		}
		it.pendingRowReservation = nil
		it.pendingRowReleaseErr = nil
	}

	// The caller may be retrying a parent-held child row. In that case the
	// child Join/validator is not entered again, so migrate this validator's
	// schema/row tokens and the complete live child ownership chain together.
	if err := context.HostContext().Err(); err == nil {
		if it.returnedRowReservation != nil {
			if it.pendingRowReleaseErr != nil || it.returnedRowReservation.Context() == context {
				// A prior failed refund remains an outstanding cleanup obligation,
				// even if this retry arrives with a different consumer context.
				if err := it.returnedRowReservation.Release(); err != nil {
					it.pendingRowReleaseErr = fmt.Errorf("Table iterator returned row release: %w", err)
					return Value{}, false, it.pendingRowReleaseErr
				}
			} else {
				// A different consumer context means the previous caller still
				// owns its published row. Keep that charge with its original ledger.
				it.returnedRowReservation.Detach()
			}
			it.returnedRowReservation = nil
			it.pendingRowReleaseErr = nil
		}
		if err := transferTableIteratorRetainedReservationsWithRootSchema(it, context, !owned && !deferEOF && chargeRow); err != nil {
			if it.pendingRowNormalized && it.indexReservation != nil {
				it.schemaReservationTransferRejected = true
			}
			return Value{}, false, fmt.Errorf("Table iterator retained reservation transfer: %w", err)
		}
	}
	// A transient child failure belongs to the consumer attempt that
	// observed it. If an intervening canceled Next was rejected before the
	// child could run, lastInnerNextErr still describes the older attempt.
	// Drop that stale snapshot when a healthy consumer resumes; a new child
	// failure below will be captured afresh for the current attempt.
	if context.HostContext().Err() == nil && isTransientTableIteratorError(it.lastInnerNextErr) {
		it.lastInnerNextType = ""
		it.lastInnerNextErr = nil
	}
	// The previous public row was released for same-context streaming or
	// detached to its original caller during a context switch. Only iterator-owned
	// schema indexes and pending child reservations follow the active context.
	var row Value
	if it.hasPendingRow {
		row = it.pendingRow
	} else {
		if err := context.HostContext().Err(); err != nil {
			// Preserve the general iterator contract: caller cancellation is
			// retryable. A Filter pipeline explicitly terminates when canceled
			// before acquiring its first row; let the outer validator honor that
			// policy instead of masking it with this preflight check.
			if !it.hasPendingRow &&
				!tableIteratorHasRetryableNextError(it.inner) &&
				tableIteratorShouldCloseOnPreCanceledContext(it.inner) {
				return Value{}, false, it.finish(err)
			}
			return Value{}, false, err
		}
		// The child iterator owns completion of its callbacks and lazy fields.
		// Deferring cancellation around its entire Next call would also commit
		// unrelated nested thunks (for example, an Expand payload) when one of
		// them cancels the host. Retain only a row that the child actually
		// publishes; if it returns a transient error, retry its own state.
		var ok bool
		var err error
		childType := fmt.Sprintf("%T", it.inner)
		it.semanticLocalGroupAtNext = tableIteratorLocalGroupFromTransparentChain(it.inner)
		if it.semanticLocalGroupAtNext == nil {
			it.semanticLocalGroupAtNext, _ = tableIteratorLocalGroupFromDeferredPipeline(it.inner)
		}
		if deferEOF {
			row, ok, err = invokeTableIteratorNextDeferredEOF(it.inner, context)
		} else if owned {
			row, ok, err = invokeTableIteratorNextOwned(it.inner, context)
		} else {
			row, ok, err = invokeTableIteratorNext(it.inner, context)
		}
		if err != nil {
			it.lastInnerNextType = childType
			it.lastInnerNextErr = err
			var cleanupOnlyErr joinCleanupOnlyError
			cleanupOnly := errors.As(err, &cleanupOnlyErr)
			// An owned parent is the semantic consumer of a completed child
			// Close diagnostic. Transparent validators must hand EOF back
			// cleanly when the error is exactly that completed diagnostic;
			// the child owner retains it for the parent's later Close call.
			if owned && !deferEOF {
				completedCloseErr := tableIteratorCompletedCloseDiagnostic(it.inner)
				if completedCloseErr != nil &&
					removeTableIteratorCloseCause(err, completedCloseErr) == nil {
					// This validator is consuming the child as owned input. Once
					// the child identifies the returned error as completed Close
					// history, defer that diagnostic to the semantic parent even
					// when another child cleanup obligation remains pending. The
					// parent still owns the child handle and will observe/retry that
					// cleanup at its own Close boundary.
					_, stateErr := tableIteratorCleanupPendingSafely(it.inner)
					if stateErr == nil {
						return Value{}, false, nil
					}
				}
			}
			if !cleanupOnly && errors.Is(err, ErrTableRetainedResourceCleanup) {
				err = joinCleanupOnlyError{err: err}
				cleanupOnly = true
			}
			// A direct nested validator can return a cleanup-only error after
			// reaching EOF and retaining its child. In that case this validator
			// is the next distinct EOF owner boundary, and finish already knows
			// how to advance the nested validator's bounded cleanup retry. Do
			// not route that EOF handoff through the generic error propagation
			// path, which would return before the parent finish boundary runs.
			if cleanupOnly && !deferEOF {
				if nested, ok := it.inner.(*validatingTableIterator); ok &&
					nested.terminalErr == nil && nested.pendingChildErr != nil {
					if cacheErr := it.releaseTransientCaches(); cacheErr != nil {
						return Value{}, false, errors.Join(err, cacheErr)
					}
					return Value{}, false, it.finish(err)
				}
			}
			// A fused Distinct wrapper can publish its own EOF handoff while
			// wrapping a nested validating iterator. The generic cleanup-only
			// propagation below returns before this validator's finish boundary,
			// leaving the public validator unaware of that independent owner.
			// A nested validator may already have closed itself while retaining
			// its leaf after a non-EOF Next failure. The fused owner has not
			// necessarily published skipChildCloseOnce yet; the nested
			// validator's closed+attached state and descendant attempt marker
			// are stronger evidence that this cleanup boundary was entered.
			// Route through finish so it can split the stable operation cause
			// from the retryable cleanup diagnostic before returning.
			if cleanupOnly && !deferEOF {
				switch fused := it.inner.(type) {
				case *filterThenProjectDistinctTableIterator:
					if nested := tableIteratorNestedValidatingChild(fused.inner); nested != nil &&
						nested.closed && nested.inner != nil && hasTableIteratorCloseAttempted(nested) {
						if cacheErr := it.releaseTransientCaches(); cacheErr != nil {
							return Value{}, false, errors.Join(err, cacheErr)
						}
						return Value{}, false, it.finish(err)
					}
				case *filterProjectDistinctTableIterator:
					if nested := tableIteratorNestedValidatingChild(fused.inner); nested != nil &&
						nested.closed && nested.inner != nil && hasTableIteratorCloseAttempted(nested) {
						if cacheErr := it.releaseTransientCaches(); cacheErr != nil {
							return Value{}, false, errors.Join(err, cacheErr)
						}
						return Value{}, false, it.finish(err)
					}
				}
				// A Join can finish its probe-side FillUp Close inside Next,
				// detach that completed child, and return the result as a
				// cleanup-only EOF signal. Unlike a pending Join cleanup handoff,
				// this completed diagnostic has already crossed the Next boundary.
				// Route this exact terminal state through finish so the public
				// validator records the one-shot Close suppression marker.
				if join, ok := it.inner.(*streamJoinIterator); ok &&
					join.completedFillUpCloseReported && join.closed &&
					join.leftCloseComplete && join.left == nil {
					if cacheErr := it.releaseTransientCaches(); cacheErr != nil {
						return Value{}, false, errors.Join(err, cacheErr)
					}
					return Value{}, false, it.finish(err)
				}
			}

			// Preserve cleanup-only diagnostics from non-EOF child failures.
			// Those retain their original owner and must not be recursively
			// retried while the same Next result propagates through wrappers.
			if err != nil {
				if cleanupOnly {
					it.deferChildCloseAfterAttempt(err)
					// Defer may publish the descendant's stable operation cause
					// while recording the cleanup handoff. Read the cause after
					// that state transition so the outer validator does not return
					// only the synthetic cleanup marker on this first Next.
					stableChildErr := tableIteratorStableTerminalError(it.inner)
					if stableChildErr != nil && !errors.Is(err, stableChildErr) {
						err = errors.Join(stableChildErr, err)
					}
					// Fused Distinct is the authoritative owner of its EOF
					// retry boundary. Mirroring its marker here creates two
					// sequential skips: the public Close consumes this validator's
					// marker and never reaches the fused retry in the same call.
					if it.skipChildCloseOnce {
						// The child already attempted Close during this Next demand.
						// Do not retry it while propagating the same cleanup-only
						// result through another validating boundary.
						it.closeAttemptedFromNext = true
					}
				}
				if errors.As(err, &cleanupOnlyErr) {
					it.deferChildCloseAfterAttempt(err)
				}
				if errors.As(err, &cleanupOnlyErr) || isTransientTableIteratorError(err) || tableIteratorHasRetryableNextError(it.inner) {
					if cacheErr := it.releaseTransientCaches(); cacheErr != nil {
						return Value{}, false, errors.Join(err, cacheErr)
					}
					return Value{}, false, err
				}
				return Value{}, false, it.finish(err)
			}
		}

		// A successful child advance supersedes the previous failed attempt.
		// Keep lastInnerNextErr only while handling the exact failing call;
		// otherwise finish(nil) at EOF can promote a recovered cancellation
		// into a permanent terminal error.
		it.lastInnerNextType = ""
		it.lastInnerNextErr = nil

		// A previous child Next may have surfaced an attempt-local EOF
		// cleanup failure. The wrapper deliberately deferred its own Close
		// once so the child could retry on a later demand. If this successful
		// demand completed that child Close attempt, discard the stale marker
		// before EOF finalization (or publishing a resumed row); otherwise the
		// old diagnostic is replayed even though the cleanup owner is gone.
		if it.skipChildCloseOnce && !deferEOF {
			pending, stateErr := tableIteratorCleanupPendingSafely(it.inner)
			if stateErr != nil {
				return Value{}, false, joinCleanupOnlyError{err: errors.Join(it.pendingChildErr, stateErr)}
			}
			if pending && !ok {
				// The child reached durable EOF, but some leaf iterators do not
				// retry Close from Next itself. Complete the deferred Close attempt
				// here rather than skipping it again in finish(nil); otherwise
				// nested validators can retain a stale pendingChildErr forever.
				attemptErr := closeTableIteratorOnceAttempt(&it.inner, &it.closeErr)
				if attemptErr != nil {
					it.pendingChildErr = attemptErr
					return Value{}, false, joinCleanupOnlyError{err: attemptErr}
				}
			}
			// A successful retry detaches the child. A completed Close diagnostic
			// is cached in closeErr and will be returned by finish(nil) below.
			if it.inner == nil || !pending {
				it.skipChildCloseOnce = false
				it.pendingChildErr = nil
			}
		}
		if !ok {
			if deferEOF {
				// The parent Equality state owns this durable EOF checkpoint.
				// It will Close both siblings together after both EOF probes.
				return Value{}, false, nil
			}
			if owned {
				// An owned child may already have completed its own EOF Close
				// and deliberately retained the diagnostic for its semantic
				// parent (for example Filter under streaming LocalGroup).
				// Do not cross that ownership boundary by calling Close again
				// from this transparent validator: doing so would surface the
				// cached diagnostic before the parent can publish its final row.
				completedCloseErr := tableIteratorCompletedCloseDiagnostic(it.inner)
				if completedCloseErr == nil {
					completedCloseErr = tableIteratorPendingCloseDiagnostic(it.inner)
				}
				if completedCloseErr != nil {
					pending, stateErr := tableIteratorCleanupPendingSafely(it.inner)
					if !pending && stateErr == nil {
						return Value{}, false, nil
					}
				}
			}
			return Value{}, false, it.finish(nil)
		}
		it.pendingRow = row
		it.hasPendingRow = true
	}

	// An upstream iterator may acquire a row and cancel the consumer before
	// returning it. Retain the row, but do not publish it to the canceled turn.
	if err := context.HostContext().Err(); err != nil {
		if cacheErr := it.releaseTransientCaches(); cacheErr != nil {
			return Value{}, false, errors.Join(err, cacheErr)
		}
		return Value{}, false, err
	}

	// Normalize before charging the outer table row. Normalization can fail
	// transiently (for example, when its byte budget is exhausted) or observe
	// cancellation. In either case the pending row remains available for retry,
	// and this evaluation has not published or charged that outer row.
	publishedRow := row
	// A transient child error can invalidate this validator's schema cache
	// after the child has already completed and retained a normalized row.
	// Rebuild the iterator-local index before publishing that pending row too;
	// otherwise the row charge transfers to the retry context but the cache
	// silently disappears from the iterator's lifetime accounting.
	if it.normalizeRows && it.columnIndexes == nil {
		reservation := newRetainedByteReservation(context)
		if err := reservation.ReserveSchema(int64(len(it.columns)), "Table iterator schema lookup"); err != nil {
			// A nested source validator may already own a schema cache from
			// an earlier successful row. If this layer cannot admit its own
			// index, release that nested transient cache so a fresh-context
			// retry does not inherit an otherwise unreachable charge.
			if cacheErr := it.releaseTransientCaches(); cacheErr != nil {
				return Value{}, false, errors.Join(err, cacheErr)
			}
			return Value{}, false, err
		}
		// Attach ownership before building the index so even an invalid
		// defensive schema follows the same retryable Close cleanup path.
		it.indexReservation = reservation
		indexes := make(map[string]int, len(it.columns))
		for index, column := range it.columns {
			if column.Name == "" {
				return Value{}, false, it.finish(fmt.Errorf("table column name must not be empty"))
			}
			if _, exists := indexes[column.Name]; exists {
				return Value{}, false, it.finish(fmt.Errorf("duplicate table column %q", column.Name))
			}
			indexes[column.Name] = index
		}
		it.columnIndexes = indexes
	}
	if it.normalizeRows && !it.pendingRowNormalized {
		rowReservation := newRetainedByteReservation(context)
		// Normalization may force lazy source fields. It is not a callback
		// commit boundary: if one of those fields cancels its evaluator, its
		// thunk must remain retryable. The child iterator owns completion of
		// any stateful transform callback; this wrapper only commits the fully
		// normalized row and its reservation after normalization succeeds.
		var normalized Value
		var err error
		if tableIteratorPreservesSparseOptionalFields(it.inner) {
			normalized, err = normalizeTableRowPreservingSparseOptionalWithIndexes(it.columns, it.columnIndexes, row, it.index, context, rowReservation)
		} else {
			normalized, err = normalizeTableRowWithIndexes(it.columns, it.columnIndexes, row, it.index, context, rowReservation)
		}
		// ExpandList constructs a fresh output RecordValue while its working
		// set is live, then releases that temporary reservation before
		// publication. The schema-ordered normalization fast path reuses the
		// record without charging it, so restore the retained output-row charge
		// here. Other row-preserving adapters keep their existing accounting.
		if err == nil && rowReservation.Bytes() == 0 && tableIteratorRequiresRetainedOutputRowReservation(it.inner) {
			fields, fieldsOK := normalized.recordFieldsView()
			if !fieldsOK {
				err = fmt.Errorf("table row %d output reservation requires a materialized record", it.index)
			} else {
				err = reserveTableConversionBytesWithReservation(
					rowReservation, 1, int64(len(fields)), "Table iterator output row retention",
				)
			}
		}
		if err != nil {
			if releaseErr := rowReservation.Release(); releaseErr != nil {
				it.pendingRowReservation = rowReservation
				it.pendingRowReleaseErr = fmt.Errorf("table row %d normalization rollback: %w", it.index, releaseErr)
				err = errors.Join(err, it.pendingRowReleaseErr)
			}
			wrapped := fmt.Errorf("table row %d: %w", it.index, err)
			if isTransientEvaluationError(err) {
				// The row remains raw, but this validator's schema index was
				// already admitted and used to resolve the sparse fields. Keep
				// that reusable cache with the pending row across a fresh-context
				// retry; only nested source caches are transient at this boundary.
				if cacheErr := releaseTableIteratorTransientCaches(it.inner); cacheErr != nil {
					return Value{}, false, errors.Join(wrapped, cacheErr)
				}
				return Value{}, false, wrapped
			}
			return Value{}, false, it.finish(wrapped)
		}
		// Keep the row reservation attached to the pending value until
		// publication succeeds. This lets retries transfer the retained bytes
		// to whichever EvaluationContext eventually receives the row.
		it.pendingRowReservation = rowReservation
		publishedRow = normalized
		it.pendingRow = publishedRow
		it.pendingRowNormalized = true
	} else if it.pendingRowNormalized {
		publishedRow = row
	}
	if it.pendingRowNormalized && it.pendingRowReservation != nil {
		if err := it.pendingRowReservation.Transfer(context); err != nil {
			if isTransientEvaluationError(err) {
				return Value{}, false, err
			}
			return Value{}, false, it.finish(err)
		}
	}

	// Cancellation may race with the final normalization step. The row-budget
	// charge is the publication boundary, so check the caller context again
	// immediately before committing it.
	if err := context.HostContext().Err(); err != nil {
		return Value{}, false, err
	}
	if chargeRow {
		if err := context.consumeRows(1); err != nil {
			if isTransientEvaluationError(err) {
				return Value{}, false, err
			}
			return Value{}, false, it.finish(err)
		}
	}

	// Publication is committed. The returned row normally transfers its
	// normalized-byte charge to the caller. Eager operators using the internal
	// unbudgeted scan path consume source rows only as temporary input, so they
	// refund that staging charge at the publication boundary instead of leaving
	// hidden input rows charged to the caller's output budget.
	if it.pendingRowReservation != nil {
		if owned {
			// A parent owns this row only until it consumes or replaces the
			// checkpoint. Keep the token attached so that parent can refund it.
			it.publishedRowReservation = it.pendingRowReservation
		} else if !chargeRow {
			if err := it.pendingRowReservation.Release(); err != nil {
				it.pendingRowReleaseErr = fmt.Errorf("Table iterator unbudgeted row release: %w", err)
				return Value{}, false, it.pendingRowReleaseErr
			}
		} else {
			// Publication transfers the retained allocation to the caller. The
			// iterator must not release that charge on its next advance: callers
			// may still hold earlier rows, including rows produced in the same
			// EvaluationContext. Detach the token while leaving the aggregate
			// budget charge with the published value's lifetime.
			it.pendingRowReservation.Detach()
		}
		it.pendingRowReservation = nil
	}
	it.index++
	it.pendingRow = Value{}
	it.hasPendingRow = false
	it.pendingRowNormalized = false
	it.schemaReservationTransferRejected = false
	return publishedRow, true, nil
}

// tableIteratorCloseAttempted reports whether Next already terminalized this
// validating wrapper and attempted child cleanup. A parent must not immediately
// issue a second Close after receiving that terminal Next error; the retained
// child remains owned and can be retried on a later demand.

func (it *validatingTableIterator) tableIteratorCloseAttempted() bool {
	// Table iteration may layer validating wrappers. An inner wrapper can
	// already have attempted EOF cleanup while the outer wrapper is still
	// propagating that result; expose both an in-flight Close attempt and its
	// one-shot deferred boundary so the parent can own the next retry.
	return it != nil && (it.closeAttemptedFromNext || it.skipChildCloseOnce || hasTableIteratorCloseAttempted(it.inner))
}

// tableIteratorCloseAttemptState reports whether an owned iterator chain
// exposes authoritative Close-attempt provenance. A missing marker is
// unknown, not equivalent to an explicit report that no Close was attempted.

func tableIteratorCloseAttemptState(iterator TableRowIterator) (attempted bool, known bool) {
	if iterator == nil {
		return false, true
	}
	switch it := iterator.(type) {
	case *validatingTableIterator:
		if it.closeAttemptedFromNext || it.skipChildCloseOnce {
			return true, true
		}
		return tableIteratorCloseAttemptState(it.inner)
	case *filterThenProjectDistinctTableIterator:
		if it.skipChildCloseOnce {
			return true, true
		}
		return tableIteratorCloseAttemptState(it.inner)
	case *filterProjectDistinctTableIterator:
		if it.skipChildCloseOnce {
			return true, true
		}
		return tableIteratorCloseAttemptState(it.inner)
	case *projectDistinctTableIterator:
		return tableIteratorCloseAttemptState(it.inner)
	case *distinctTableIterator:
		return tableIteratorCloseAttemptState(it.inner)
	case *localGroupStreamingIterator:
		if it.closeAttemptedFromNext {
			return true, true
		}
		return tableIteratorCloseAttemptState(it.inner)
	case *conditionTableIterator:
		return tableIteratorCloseAttemptState(it.inner)
	case *tableViewIterator:
		return tableIteratorCloseAttemptState(it.inner)
	case *renameTableRowsIterator:
		return tableIteratorCloseAttemptState(it.inner)
	case *demoteHeadersIterator:
		return tableIteratorCloseAttemptState(it.inner)
	case *windowTableIterator:
		return tableIteratorCloseAttemptState(it.inner)
	case *filterTableIterator:
		return tableIteratorCloseAttemptState(it.inner)
	case *transformTableIterator:
		return tableIteratorCloseAttemptState(it.inner)
	case *projectFilterTableIterator:
		return tableIteratorCloseAttemptState(it.inner)
	case *filterProjectTableIterator:
		return tableIteratorCloseAttemptState(it.inner)
	case *fusedFilterTableIterator:
		return tableIteratorCloseAttemptState(it.inner)
	case *lastNTableIterator:
		return tableIteratorCloseAttemptState(it.inner)
	case *deferredTableIterator:
		return tableIteratorCloseAttemptState(it.inner)
	case *transformColumnsTableIterator:
		return tableIteratorCloseAttemptState(it.inner)
	case *expandListColumnIterator:
		return tableIteratorCloseAttemptState(it.inner)
	case *expandTableColumnIterator:
		a, ak := tableIteratorCloseAttemptState(it.outer)
		b, bk := tableIteratorCloseAttemptState(it.nested)
		return a || b, ak && bk
	case *groupLazyIterator:
		a, ak := tableIteratorCloseAttemptState(it.sourceIterator)
		b, bk := tableIteratorCloseAttemptState(it.inner)
		return it.closeAttemptedFromNext || a || b, ak && bk
	}
	if owner, ok := iterator.(interface{ tableIteratorCloseAttempted() bool }); ok {
		return owner.tableIteratorCloseAttempted(), true
	}
	return false, false
}

func hasTableIteratorCloseAttempted(iterator TableRowIterator) bool {
	if iterator == nil {
		return false
	}
	// Operator wrappers can sit between two validating wrappers. Walk the
	// same owned-child chain used by terminal-error inspection so an inner
	// validating iterator's EOF Close attempt is not hidden by an adapter.
	switch it := iterator.(type) {
	case *validatingTableIterator:
		// Close marks the validator closed before invoking its child. During
		// that callback the Next-owned marker is not published yet, but a
		// retained inner pointer proves that this Close boundary has already
		// entered and must not be re-entered by an enclosing fused Next unwind.
		return it.closeAttemptedFromNext || it.skipChildCloseOnce ||
			it.closeInProgress || hasTableIteratorCloseAttempted(it.inner)
	case *localGroupStreamingIterator:
		return it.closeAttemptedFromNext || hasTableIteratorCloseAttempted(it.inner)
	case *streamJoinIterator:
		return it.leftCloseAttemptedFromNext || hasTableIteratorCloseAttempted(it.left)
	case *conditionTableIterator:
		return hasTableIteratorCloseAttempted(it.inner)
	case *tableViewIterator:
		return hasTableIteratorCloseAttempted(it.inner)
	case *renameTableRowsIterator:
		return hasTableIteratorCloseAttempted(it.inner)
	case *demoteHeadersIterator:
		return hasTableIteratorCloseAttempted(it.inner)
	case *windowTableIterator:
		return hasTableIteratorCloseAttempted(it.inner)
	case *filterTableIterator:
		return hasTableIteratorCloseAttempted(it.inner)
	case *transformTableIterator:
		return hasTableIteratorCloseAttempted(it.inner)
	case *projectFilterTableIterator:
		return hasTableIteratorCloseAttempted(it.inner)
	case *filterProjectTableIterator:
		return hasTableIteratorCloseAttempted(it.inner)
	case *fusedFilterTableIterator:
		return hasTableIteratorCloseAttempted(it.inner)
	case *lastNTableIterator:
		return hasTableIteratorCloseAttempted(it.inner)
	case *deferredTableIterator:
		return hasTableIteratorCloseAttempted(it.inner)
	case *transformColumnsTableIterator:
		return hasTableIteratorCloseAttempted(it.inner)
	case *expandListColumnIterator:
		return hasTableIteratorCloseAttempted(it.inner)
	case *expandTableColumnIterator:
		return hasTableIteratorCloseAttempted(it.outer) || hasTableIteratorCloseAttempted(it.nested)
	case *groupLazyIterator:
		return it.closeAttemptedFromNext || hasTableIteratorCloseAttempted(it.sourceIterator) || hasTableIteratorCloseAttempted(it.inner)
	case *filterThenProjectDistinctTableIterator:
		return it.skipChildCloseOnce || hasTableIteratorCloseAttempted(it.inner)
	case *filterProjectDistinctTableIterator:
		return it.skipChildCloseOnce || hasTableIteratorCloseAttempted(it.inner)
	case *projectDistinctTableIterator:
		return hasTableIteratorCloseAttempted(it.inner)
	case *distinctTableIterator:
		return hasTableIteratorCloseAttempted(it.inner)
	}
	owner, ok := iterator.(interface{ tableIteratorCloseAttempted() bool })
	return ok && owner.tableIteratorCloseAttempted()
}

// hasLocalGroupNextCloseHandoff reports whether a LocalGroup has already
// attempted EOF cleanup while returning its final row. The first explicit
// Close must reach that semantic owner without clearing its marker; LocalGroup
// then reports the existing attempt diagnostic and the following Close retries.
// tableIteratorHasLocalGroupCleanupProbeOwner reports whether a LocalGroup
// owns cleanup-state inspection anywhere below a transparent/composed iterator
// chain. The public validator must not invoke the same user probe independently:
// LocalGroup probes at its own Close boundary, including ordinary explicit
// Close retries that do not carry a Next-close handoff marker.
func tableIteratorHasLocalGroupCleanupProbeOwner(iterator TableRowIterator) bool {
	if iterator == nil {
		return false
	}
	switch it := iterator.(type) {
	case *localGroupStreamingIterator:
		return true
	case *streamJoinIterator:
		return tableIteratorHasLocalGroupCleanupProbeOwner(it.left)
	case *validatingTableIterator:
		return tableIteratorHasLocalGroupCleanupProbeOwner(it.inner)
	case *filterThenProjectDistinctTableIterator:
		return tableIteratorHasLocalGroupCleanupProbeOwner(it.inner)
	case *filterProjectDistinctTableIterator:
		return tableIteratorHasLocalGroupCleanupProbeOwner(it.inner)
	case *projectDistinctTableIterator:
		return tableIteratorHasLocalGroupCleanupProbeOwner(it.inner)
	case *distinctTableIterator:
		return tableIteratorHasLocalGroupCleanupProbeOwner(it.inner)
	case *filterTableIterator:
		return tableIteratorHasLocalGroupCleanupProbeOwner(it.inner)
	case *projectFilterTableIterator:
		return tableIteratorHasLocalGroupCleanupProbeOwner(it.inner)
	case *filterProjectTableIterator:
		return tableIteratorHasLocalGroupCleanupProbeOwner(it.inner)
	case *fusedFilterTableIterator:
		return tableIteratorHasLocalGroupCleanupProbeOwner(it.inner)
	case *transformTableIterator:
		return tableIteratorHasLocalGroupCleanupProbeOwner(it.inner)
	case *conditionTableIterator:
		return tableIteratorHasLocalGroupCleanupProbeOwner(it.inner)
	case *tableViewIterator:
		return tableIteratorHasLocalGroupCleanupProbeOwner(it.inner)
	case *renameTableRowsIterator:
		return tableIteratorHasLocalGroupCleanupProbeOwner(it.inner)
	case *demoteHeadersIterator:
		return tableIteratorHasLocalGroupCleanupProbeOwner(it.inner)
	case *windowTableIterator:
		return tableIteratorHasLocalGroupCleanupProbeOwner(it.inner)
	case *lastNTableIterator:
		return tableIteratorHasLocalGroupCleanupProbeOwner(it.inner)
	case *deferredTableIterator:
		return tableIteratorHasLocalGroupCleanupProbeOwner(it.inner)
	case *transformColumnsTableIterator:
		return tableIteratorHasLocalGroupCleanupProbeOwner(it.inner)
	case *expandListColumnIterator:
		return tableIteratorHasLocalGroupCleanupProbeOwner(it.inner)
	case *expandTableColumnIterator:
		return tableIteratorHasLocalGroupCleanupProbeOwner(it.outer) ||
			tableIteratorHasLocalGroupCleanupProbeOwner(it.nested)
	case *groupLazyIterator:
		return tableIteratorHasLocalGroupCleanupProbeOwner(it.sourceIterator) ||
			tableIteratorHasLocalGroupCleanupProbeOwner(it.inner)
	}
	return false
}

func hasLocalGroupNextCloseHandoff(iterator TableRowIterator) bool {
	if iterator == nil {
		return false
	}
	switch it := iterator.(type) {
	case *localGroupStreamingIterator:
		// A Next-owned EOF Close diagnostic can already have been surfaced by
		// the public validating wrapper. Keep it eligible for the following
		// explicit Close after the one-shot marker has been consumed.
		return it.closeAttemptedFromNext || it.descendantNextCloseHandoffPublished || (it.done && it.closed &&
			(it.closeErr != nil || it.completedChildCloseErr != nil || it.completedEqualityCloseErr != nil))
	case *streamJoinIterator:
		return hasLocalGroupNextCloseHandoff(it.left)
	case *validatingTableIterator:
		return hasLocalGroupNextCloseHandoff(it.inner)
	case *filterThenProjectDistinctTableIterator:
		return hasLocalGroupNextCloseHandoff(it.inner)
	case *filterProjectDistinctTableIterator:
		return hasLocalGroupNextCloseHandoff(it.inner)
	case *projectDistinctTableIterator:
		return hasLocalGroupNextCloseHandoff(it.inner)
	case *distinctTableIterator:
		return hasLocalGroupNextCloseHandoff(it.inner)
	case *filterTableIterator:
		return hasLocalGroupNextCloseHandoff(it.inner)
	case *projectFilterTableIterator:
		return hasLocalGroupNextCloseHandoff(it.inner)
	case *filterProjectTableIterator:
		return hasLocalGroupNextCloseHandoff(it.inner)
	case *fusedFilterTableIterator:
		return hasLocalGroupNextCloseHandoff(it.inner)
	case *transformTableIterator:
		return hasLocalGroupNextCloseHandoff(it.inner)
	case *conditionTableIterator:
		return hasLocalGroupNextCloseHandoff(it.inner)
	case *tableViewIterator:
		return hasLocalGroupNextCloseHandoff(it.inner)
	case *renameTableRowsIterator:
		return hasLocalGroupNextCloseHandoff(it.inner)
	case *demoteHeadersIterator:
		return hasLocalGroupNextCloseHandoff(it.inner)
	case *windowTableIterator:
		return hasLocalGroupNextCloseHandoff(it.inner)
	case *lastNTableIterator:
		return hasLocalGroupNextCloseHandoff(it.inner)
	case *deferredTableIterator:
		return hasLocalGroupNextCloseHandoff(it.inner)
	case *transformColumnsTableIterator:
		return hasLocalGroupNextCloseHandoff(it.inner)
	case *expandListColumnIterator:
		return hasLocalGroupNextCloseHandoff(it.inner)
	case *expandTableColumnIterator:
		return hasLocalGroupNextCloseHandoff(it.outer) || hasLocalGroupNextCloseHandoff(it.nested)
	case *groupLazyIterator:
		return hasLocalGroupNextCloseHandoff(it.sourceIterator) || hasLocalGroupNextCloseHandoff(it.inner)
	}
	return false
}

// consumeLocalGroupNextCloseHandoff advances only the semantic LocalGroup
// handoff. Descendant provenance remains intact until the next explicit Close,
// which clears the full chain immediately before performing the actual retry.
func consumeLocalGroupNextCloseHandoff(iterator TableRowIterator) bool {
	if iterator == nil {
		return false
	}
	switch it := iterator.(type) {
	case *localGroupStreamingIterator:
		if !it.closeAttemptedFromNext && !it.descendantNextCloseHandoffPublished {
			return false
		}
		// Consume the semantic LocalGroup publication as one boundary. The
		// nested child's Next-close provenance remains armed until the explicit
		// retry clears the descendant chain, but this publication must not make
		// the public validator publish the same handoff a second time.
		it.closeAttemptedFromNext = false
		it.descendantNextCloseHandoffPublished = false
		return true
	case *streamJoinIterator:
		// StreamJoin owns its left/probe iterator. Consume only the LocalGroup
		// handoff in that branch; pending equality cursors have independent
		// cleanup provenance and are not part of this semantic handoff.
		return consumeLocalGroupNextCloseHandoff(it.left)
	case *validatingTableIterator:
		return consumeLocalGroupNextCloseHandoff(it.inner)
	case *filterThenProjectDistinctTableIterator:
		return consumeLocalGroupNextCloseHandoff(it.inner)
	case *filterProjectDistinctTableIterator:
		return consumeLocalGroupNextCloseHandoff(it.inner)
	case *projectDistinctTableIterator:
		return consumeLocalGroupNextCloseHandoff(it.inner)
	case *distinctTableIterator:
		return consumeLocalGroupNextCloseHandoff(it.inner)
	case *filterTableIterator:
		return consumeLocalGroupNextCloseHandoff(it.inner)
	case *projectFilterTableIterator:
		return consumeLocalGroupNextCloseHandoff(it.inner)
	case *filterProjectTableIterator:
		return consumeLocalGroupNextCloseHandoff(it.inner)
	case *fusedFilterTableIterator:
		return consumeLocalGroupNextCloseHandoff(it.inner)
	case *transformTableIterator:
		return consumeLocalGroupNextCloseHandoff(it.inner)
	case *conditionTableIterator:
		return consumeLocalGroupNextCloseHandoff(it.inner)
	case *tableViewIterator:
		return consumeLocalGroupNextCloseHandoff(it.inner)
	case *renameTableRowsIterator:
		return consumeLocalGroupNextCloseHandoff(it.inner)
	case *demoteHeadersIterator:
		return consumeLocalGroupNextCloseHandoff(it.inner)
	case *windowTableIterator:
		return consumeLocalGroupNextCloseHandoff(it.inner)
	case *lastNTableIterator:
		return consumeLocalGroupNextCloseHandoff(it.inner)
	case *deferredTableIterator:
		return consumeLocalGroupNextCloseHandoff(it.inner)
	case *transformColumnsTableIterator:
		return consumeLocalGroupNextCloseHandoff(it.inner)
	case *expandListColumnIterator:
		return consumeLocalGroupNextCloseHandoff(it.inner)
	case *expandTableColumnIterator:
		consumedOuter := consumeLocalGroupNextCloseHandoff(it.outer)
		consumedNested := consumeLocalGroupNextCloseHandoff(it.nested)
		return consumedOuter || consumedNested
	case *groupLazyIterator:
		consumedSource := consumeLocalGroupNextCloseHandoff(it.sourceIterator)
		consumedInner := consumeLocalGroupNextCloseHandoff(it.inner)
		return consumedSource || consumedInner
	}
	return false
}

// clearTableIteratorCloseAttemptedFromNext advances an owned iterator chain
// to its next explicit cleanup boundary. Semantic owners retain their marker
// through the first caller Close after terminal Next, then clear it when an
// ancestor begins the following explicit retry so the actual child cleanup
// is reached exactly once.

func clearTableIteratorCloseAttemptedFromNext(iterator TableRowIterator) {
	if iterator == nil {
		return
	}
	switch it := iterator.(type) {
	case *validatingTableIterator:
		it.closeAttemptedFromNext = false
		// An explicit retry at an ancestor starts a new cleanup attempt for
		// the entire owned chain. Descendant validators must not each consume
		// their own stale Next-close deferral; the nearest semantic owner
		// (for example LocalGroup) retains its own retry boundary.
		it.skipChildCloseOnce = false
		clearTableIteratorCloseAttemptedFromNext(it.inner)
	case *conditionTableIterator:
		clearTableIteratorCloseAttemptedFromNext(it.inner)
	case *tableViewIterator:
		clearTableIteratorCloseAttemptedFromNext(it.inner)
	case *renameTableRowsIterator:
		clearTableIteratorCloseAttemptedFromNext(it.inner)
	case *demoteHeadersIterator:
		clearTableIteratorCloseAttemptedFromNext(it.inner)
	case *windowTableIterator:
		clearTableIteratorCloseAttemptedFromNext(it.inner)
	case *filterTableIterator:
		clearTableIteratorCloseAttemptedFromNext(it.inner)
	case *transformTableIterator:
		clearTableIteratorCloseAttemptedFromNext(it.inner)
	case *projectFilterTableIterator:
		clearTableIteratorCloseAttemptedFromNext(it.inner)
	case *filterProjectTableIterator:
		clearTableIteratorCloseAttemptedFromNext(it.inner)
	case *fusedFilterTableIterator:
		clearTableIteratorCloseAttemptedFromNext(it.inner)
	case *lastNTableIterator:
		clearTableIteratorCloseAttemptedFromNext(it.inner)
	case *deferredTableIterator:
		clearTableIteratorCloseAttemptedFromNext(it.inner)
	case *transformColumnsTableIterator:
		clearTableIteratorCloseAttemptedFromNext(it.inner)
	case *expandListColumnIterator:
		clearTableIteratorCloseAttemptedFromNext(it.inner)
	case *expandTableColumnIterator:
		clearTableIteratorCloseAttemptedFromNext(it.outer)
		clearTableIteratorCloseAttemptedFromNext(it.nested)
	case *groupLazyIterator:
		it.closeAttemptedFromNext = false
		clearTableIteratorCloseAttemptedFromNext(it.sourceIterator)
		clearTableIteratorCloseAttemptedFromNext(it.inner)
	case *localGroupStreamingIterator:
		// An ancestor invoking this helper is advancing a fresh explicit
		// cleanup boundary. Clear LocalGroup's own one-shot Next-close marker
		// and its already-published descendant handoff together; otherwise
		// fused Close can consume the same descendant publication repeatedly
		// without ever entering the retained child Close retry.
		it.closeAttemptedFromNext = false
		it.descendantNextCloseHandoffPublished = false
		clearTableIteratorCloseAttemptedFromNext(it.inner)
		clearValueEqualityStateCloseAttemptedFromNext(it.candidateEquality)
	case *filterThenProjectDistinctTableIterator:
		// An ancestor has advanced to a new explicit Close boundary. Clear
		// this fused owner's stale one-shot handoff as well as descendant
		// provenance so this Close can reach the retained child.
		it.skipChildCloseOnce = false
		clearTableIteratorCloseAttemptedFromNext(it.inner)
	case *filterProjectDistinctTableIterator:
		it.skipChildCloseOnce = false
		clearTableIteratorCloseAttemptedFromNext(it.inner)
	case *projectDistinctTableIterator:
		clearTableIteratorCloseAttemptedFromNext(it.inner)
	case *distinctTableIterator:
		it.skipChildCloseOnce = false
		clearTableIteratorCloseAttemptedFromNext(it.inner)
	case *streamJoinIterator:
		// Join owns both its probe iterator and any table cursors retained by
		// an interrupted composite-key equality comparison. A new ancestor
		// cleanup boundary must advance both ownership branches.
		it.leftCloseAttemptedFromNext = false
		clearTableIteratorCloseAttemptedFromNext(it.left)
		clearValueEqualityStateCloseAttemptedFromNext(it.pendingEquality)
	default:
		if owner, ok := iterator.(interface{ tableIteratorClearCloseAttemptedFromNext() }); ok {
			owner.tableIteratorClearCloseAttemptedFromNext()
		}
	}
}

// tableIteratorStableTerminalError returns the original terminal Next error,
// preferring the innermost validating wrapper so attempt-local Close failures
// do not become part of the stable source-read diagnostic.

func (it *validatingTableIterator) tableIteratorStableTerminalError() error {
	if it == nil {
		return nil
	}
	if childErr := tableIteratorStableTerminalError(it.inner); childErr != nil {
		return childErr
	}
	return it.terminalErr
}

func tableIteratorStableTerminalError(iterator TableRowIterator) error {
	if iterator == nil {
		return nil
	}
	// Walk known operator wrappers instead of stopping at the first wrapper
	// that lacks the optional diagnostic method. A wrapper may have cached a
	// joined Next+Close result in terminalErr; remove its separately retained
	// closeErr before returning the stable source/read cause to stats.
	switch it := iterator.(type) {
	case *validatingTableIterator:
		if childErr := tableIteratorStableTerminalError(it.inner); childErr != nil {
			return childErr
		}
		// A terminal Next result may already include a child Close failure
		// that was retained as pendingChildErr rather than promoted to closeErr.
		// Exclude both attempt-local cleanup fields for concurrent waiters.
		stable := removeTableIteratorCloseCause(it.terminalErr, it.closeErr)
		stable = removeTableIteratorCloseCause(stable, it.pendingChildErr)
		// finish marks a pure completed child Close result as already
		// published through terminalErr so explicit Close can replay it.
		// That terminal slot is not an independent source/read failure and
		// must not be treated as LocalGroup's stable operation cause.
		if it.completedCloseOnlyReportedToClose && sameTableIteratorCloseCauses(stable, it.terminalErr) {
			// Only the explicit close-only marker proves that terminalErr is
			// itself a completed Close event. terminalErrReportedToClose also
			// applies to joined operation+cleanup failures whose operation cause
			// must remain available to parents after the child detaches.
			stable = nil
		}
		return stable
	case *conditionTableIterator:
		return tableIteratorStableTerminalError(it.inner)
	case *tableViewIterator:
		if childErr := tableIteratorStableTerminalError(it.inner); childErr != nil {
			return childErr
		}
		return removeTableIteratorCloseCause(it.terminalErr, it.closeErr)
	case *windowTableIterator:
		if childErr := tableIteratorStableTerminalError(it.inner); childErr != nil {
			return childErr
		}
		return removeTableIteratorCloseCause(it.terminalErr, it.closeErr)
	case *filterTableIterator:
		if childErr := tableIteratorStableTerminalError(it.inner); childErr != nil {
			return childErr
		}
		return removeTableIteratorCloseCause(it.terminalErr, it.closeErr)
	case *transformTableIterator:
		if childErr := tableIteratorStableTerminalError(it.inner); childErr != nil {
			return childErr
		}
		// finish snapshots the stable child terminal cause before Close
		// detaches the child. Do not subtract closeErr here: the cached close
		// aggregate can itself contain the same terminal cause when cleanup
		// completed through a plain close helper.
		return it.terminalErr
	case *transformColumnsTableIterator:
		if childErr := tableIteratorStableTerminalError(it.inner); childErr != nil {
			return childErr
		}
		return removeTableIteratorCloseCause(it.terminalErr, it.closeErr)
	case *projectFilterTableIterator:
		if childErr := tableIteratorStableTerminalError(it.inner); childErr != nil {
			return childErr
		}
		return removeTableIteratorCloseCause(it.terminalErr, it.closeErr)
	case *filterProjectTableIterator:
		if childErr := tableIteratorStableTerminalError(it.inner); childErr != nil {
			return childErr
		}
		return removeTableIteratorCloseCause(it.terminalErr, it.closeErr)
	case *fusedFilterTableIterator:
		if childErr := tableIteratorStableTerminalError(it.inner); childErr != nil {
			return childErr
		}
		return removeTableIteratorCloseCause(it.terminalErr, it.closeErr)
	case *filterThenProjectDistinctTableIterator:
		if childErr := tableIteratorStableTerminalError(it.inner); childErr != nil {
			return childErr
		}
		return removeTableIteratorCloseCause(it.terminalErr, it.closeErr)
	case *filterProjectDistinctTableIterator:
		if childErr := tableIteratorStableTerminalError(it.inner); childErr != nil {
			return childErr
		}
		return removeTableIteratorCloseCause(it.terminalErr, it.closeErr)
	case *distinctTableIterator:
		if childErr := tableIteratorStableTerminalError(it.inner); childErr != nil {
			return childErr
		}
		// finish snapshots the stable child terminal cause before Close
		// detaches the child. Do not subtract closeErr here: the cached close
		// aggregate can itself contain the same terminal cause when cleanup
		// completed through a plain close helper.
		return it.terminalErr
	case *streamJoinIterator:
		// This accessor separates the stable operation cause from completed
		// Close history; it is not a request to replay the public terminal
		// aggregate. Even after Next published that aggregate, semantic owners
		// still need the read/build cause so they can exclude only that cause
		// from their own Close result while preserving an independent probe
		// Close diagnostic.
		if childErr := tableIteratorStableTerminalError(it.left); childErr != nil {
			return childErr
		}
		stable := removeTableIteratorCloseCause(it.terminalErr, it.closeErr)
		stable = removeTableIteratorCloseCause(stable, it.pendingChildErr)
		stable = removeTableIteratorCloseCause(stable, it.closeCleanupErr)
		stable = removeTableIteratorCloseCause(stable, it.resourceCleanupErr)
		return removeTableIteratorCloseCause(
			stable, tableIteratorPendingCloseAttemptDiagnostic(it.left),
		)
	case *lastNTableIterator:
		if childErr := tableIteratorStableTerminalError(it.inner); childErr != nil {
			return childErr
		}
		// finish snapshots the stable child terminal cause before Close
		// detaches the child. Do not subtract closeErr here: the cached close
		// aggregate can itself contain the same terminal cause when cleanup
		// completed through a plain close helper.
		return it.terminalErr
	case *groupLazyIterator:
		if childErr := tableIteratorStableTerminalError(it.sourceIterator); childErr != nil {
			return childErr
		}
		if childErr := tableIteratorStableTerminalError(it.inner); childErr != nil {
			return childErr
		}
		return removeTableIteratorCloseCause(it.terminalErr, it.closeErr)
	case *fillUpTableIterator:
		// FillUp's terminal result may include a source Close failure that it
		// already retained in closeErr. That completed cleanup diagnostic was
		// published by Next, not a stable read failure; exclude it so parent
		// validators do not promote it to their own terminal channel and replay
		// it from a later explicit Close. Preserve any independent read cause.
		return removeTableIteratorCloseCause(it.terminalErr, it.closeErr)
	case *deferredTableIterator:
		// Lazy-open wrappers do not own a terminal Next result. Preserve the
		// stable cause from the opened child so callers can distinguish a
		// source-read failure followed by cleanup from cleanup-only EOF.
		return tableIteratorStableTerminalError(it.inner)
	case *localGroupStreamingIterator:
		// LocalGroup is the semantic owner of its source and aggregation
		// cleanup. A descendant validator can retain a completed source-Close
		// failure in its terminal slot when that failure was produced while
		// unwinding EOF. Do not let that cleanup cause escape as the stable
		// operation error merely because the descendant still exposes it through
		// tableIteratorStableTerminalError.
		// Pending handoff snapshots can contain the original Next cause joined
		// with a Close diagnostic. They are not safe exclusions when deriving
		// the stable operation cause from terminalErr: subtracting the whole
		// snapshot can erase that operation cause itself. Use independently
		// owned completed-Close and reservation channels here; the pending
		// diagnostic is filtered separately at the LocalGroup owner boundary.
		cleanupErr := joinTableIteratorCloseErrors(
			it.closeErr,
			it.completedChildCloseErr,
			it.completedEqualityCloseErr,
			it.reservationReleaseErr,
			tableIteratorCompletedCloseDiagnostic(it.inner),
			tableIteratorPendingCloseDiagnostic(it.inner),
			tableIteratorPendingCloseAttemptDiagnostic(it.inner),
		)
		childErr := removeTableIteratorCloseCause(
			tableIteratorStableTerminalError(it.inner), cleanupErr,
		)
		if childErr != nil {
			return childErr
		}
		// Keep the operation's stable Next/EOF cause separate from completed
		// child Close history. Subtract every independently retained cleanup
		// channel before returning this semantic owner's terminal snapshot.
		return removeTableIteratorCloseCause(it.terminalErr, cleanupErr)
	}
	owner, ok := iterator.(interface{ tableIteratorStableTerminalError() error })
	if !ok {
		return nil
	}
	return owner.tableIteratorStableTerminalError()
}

func (it *validatingTableIterator) tableIteratorPreservesSparseOptionalFields() bool {
	return it != nil && tableIteratorPreservesSparseOptionalFields(it.inner)
}

func (it *validatingTableIterator) tableIteratorCleanupPendingWithError() (bool, error) {
	// A retained child reference is an ownership relationship, not proof of
	// outstanding cleanup. Forward both the child's state and any probe panic;
	// returning only the boolean would silently discard the diagnostic at
	// every validator boundary in a composed iterator pipeline.
	childPending, childStateErr := tableIteratorCleanupPendingSafely(it.inner)
	pending := childPending || childStateErr != nil ||
		it.indexReservation != nil || it.pendingRowReservation != nil ||
		it.publishedRowReservation != nil || it.returnedRowReservation != nil
	return pending, childStateErr
}

func (it *validatingTableIterator) tableIteratorCleanupPending() bool {
	pending, _ := it.tableIteratorCleanupPendingWithError()
	return pending
}

// adoptPublishedRowReservation transfers the validator's published-row
// token to a parent that is retaining the same row. The token is charged to
// the destination context and expanded to at least requiredBytes before the
// validator relinquishes its pointer. A rejected transfer leaves ownership
// untouched, so the caller can retry without losing the published row.
func (it *validatingTableIterator) adoptPublishedRowReservation(ctx *EvaluationContext, requiredBytes int64) (*retainedByteReservation, bool, error) {
	if it == nil || it.publishedRowReservation == nil {
		return nil, false, nil
	}
	token := it.publishedRowReservation
	token.mu.Lock()
	ownedBytes := token.bytes
	token.mu.Unlock()
	additional := int64(0)
	if requiredBytes > ownedBytes {
		additional = requiredBytes - ownedBytes
	}
	// Transfer and grow as two reservation operations. Transfer is a
	// no-op when the source and destination are already the same context;
	// TransferAndReserve's cross-owner path would otherwise attempt an
	// unnecessary combined handoff for this common case. If growth is
	// rejected, the token remains attached to this validator (possibly
	// owned by the retry context) and can be transferred again on retry.
	if err := token.Transfer(ctx); err != nil {
		return nil, false, err
	}
	if err := token.Reserve(additional); err != nil {
		return nil, false, err
	}
	// Iterators are single-consumer state machines. Keep the identity check as
	// a defensive guard so a future concurrent owner cannot silently detach a
	// replacement token.
	if it.publishedRowReservation != token {
		return nil, false, fmt.Errorf("published row reservation changed during adoption")
	}
	it.publishedRowReservation = nil
	return token, true, nil
}

func (it *validatingTableIterator) publishedRowReservationBytes() int64 {
	if it == nil || it.publishedRowReservation == nil {
		return 0
	}
	return it.publishedRowReservation.Bytes()
}

func (it *validatingTableIterator) releasePublishedRowReservation() error {
	if it == nil {
		return nil
	}
	// Published-row, descendant-row, and schema-index refunds are independent
	// ownership obligations. Attempt them in the established observable order
	// even when an earlier refund fails; each failed token remains attached
	// for its own retry instead of blocking unrelated cleanup.
	var releaseErr error
	if it.publishedRowReservation != nil {
		if err := it.publishedRowReservation.Release(); err != nil {
			releaseErr = errors.Join(releaseErr, fmt.Errorf("Table iterator published row release: %w", err))
		} else {
			it.publishedRowReservation = nil
		}
	}
	if err := releaseOwnedTableIteratorRow(it.inner); err != nil {
		releaseErr = errors.Join(releaseErr, fmt.Errorf("Table iterator published row release: %w", err))
	}
	if it.publishedRowReservation == nil && releaseErr == nil {
		// The schema index is a transient cache for the owned row checkpoint.
		// Dropping columnIndexes without releasing its token lets the next Next
		// rebuild the map and overwrite indexReservation, orphaning the prior
		// context's charge. Keep both attached when the refund fails so retry can
		// reuse the cache and retry the same token.
		if it.indexReservation != nil {
			if err := it.indexReservation.Release(); err != nil {
				releaseErr = fmt.Errorf("Table iterator schema index published-row release: %w", err)
			} else {
				it.indexReservation = nil
			}
		}
		if releaseErr == nil {
			it.columnIndexes = nil
		}
	}
	return releaseErr
}

func (it *validatingTableIterator) releaseTransientCaches() error {
	if it == nil {
		return nil
	}
	// A normalized pending row and its schema index form one retained
	// checkpoint, so keep that index with the row across retry. A raw pending
	// row has not consumed the index yet: its parent may be unable to admit the
	// normalization working set, and the index must be refunded to the failed
	// context so the retry can rebuild it under the new context.
	if (!it.hasPendingRow || !it.pendingRowNormalized) && it.indexReservation != nil {
		if err := it.indexReservation.Release(); err != nil {
			return fmt.Errorf("Table iterator schema index transient release: %w", err)
		}
		it.indexReservation = nil
		it.columnIndexes = nil
	}
	return releaseTableIteratorTransientCaches(it.inner)
}

// tableIteratorLocalGroupFromTransparentChain finds the semantic LocalGroup
// owner behind the deferred/validating adapters used by fused pipelines.
// Keep this traversal deliberately transparent: these wrappers do not own
// the source Close diagnostic and must not hide the owner's retry handoff.
func tableIteratorLocalGroupFromTransparentChain(iterator TableRowIterator) *localGroupStreamingIterator {
	for iterator != nil {
		switch child := iterator.(type) {
		case *localGroupStreamingIterator:
			return child
		case *streamJoinIterator:
			// JoinGroup owns the left probe pipeline; the right side is the
			// lookup/build input and is not the semantic LocalGroup owner.
			iterator = child.left
		case *deferredTableIterator:
			if child.semanticLocalGroup != nil {
				return child.semanticLocalGroup
			}
			iterator = child.inner
		case *validatingTableIterator:
			if child.semanticLocalGroupAtTerminal != nil {
				return child.semanticLocalGroupAtTerminal
			}
			iterator = child.inner
		case *filterThenProjectDistinctTableIterator:
			iterator = child.inner
		case *filterProjectDistinctTableIterator:
			iterator = child.inner
		case *projectDistinctTableIterator:
			iterator = child.inner
		case *distinctTableIterator:
			iterator = child.inner
		case *filterTableIterator:
			iterator = child.inner
		case *projectFilterTableIterator:
			iterator = child.inner
		case *filterProjectTableIterator:
			if child.semanticLocalGroup != nil {
				return child.semanticLocalGroup
			}
			iterator = child.inner
		case *fusedFilterTableIterator:
			iterator = child.inner
		case *transformTableIterator:
			iterator = child.inner
		case *conditionTableIterator:
			iterator = child.inner
		case *tableViewIterator:
			iterator = child.inner
		case *renameTableRowsIterator:
			iterator = child.inner
		case *demoteHeadersIterator:
			iterator = child.inner
		case *windowTableIterator:
			iterator = child.inner
		case *lastNTableIterator:
			iterator = child.inner
		case *transformColumnsTableIterator:
			iterator = child.inner
		case *expandListColumnIterator:
			iterator = child.inner
		case *expandTableColumnIterator:
			// Prefer the outer stream: a nested expansion is not the owner
			// of the parent pipeline's source/probe cleanup.
			iterator = child.outer
		case *groupLazyIterator:
			if group := tableIteratorLocalGroupFromTransparentChain(child.sourceIterator); group != nil {
				return group
			}
			iterator = child.inner
		default:
			return nil
		}
	}
	return nil
}

func (it *validatingTableIterator) Close() error {
	// Keep active-Close provenance separate from the persistent closed state.
	// A failed explicit Close can leave closed=true and inner!=nil across calls;
	// that retained ownership must not masquerade as an in-flight Close retry.
	previousCloseInProgress := it.closeInProgress
	it.closeInProgress = true
	defer func() { it.closeInProgress = previousCloseInProgress }()

	// A fully detached validator has no remaining cleanup owner to retry.
	// Rebuilding its aggregate from terminalErr/closeErr can produce a
	// different error identity on every explicit Close even though the
	// diagnostic is semantically unchanged. Match the terminal-result
	// contract used by other iterator owners: once the first result is cached
	// and every reservation/child handle is gone, replay that exact result.
	// finish may publish the complete Next+Close aggregate after Close has
	// already detached the child. In that path closedResultFromClose is false,
	// and the Close-only channels can be empty after terminal-cause filtering;
	// the cached aggregate is still authoritative when it contains a cause
	// independent of the operation error already reported by Next.
	hasDetachedCleanupResult := it.closedResultFromClose || it.closeErr != nil || it.pendingChildErr != nil
	if !hasDetachedCleanupResult && it.terminalErr != nil {
		hasDetachedCleanupResult = removeTableIteratorCloseCause(
			it.closedResultErr, it.terminalErr,
		) != nil
	}
	if it.closed && it.closedResultErr != nil && it.inner == nil &&
		it.publishedRowReservation == nil && it.pendingRowReservation == nil &&
		it.returnedRowReservation == nil && it.indexReservation == nil &&
		hasDetachedCleanupResult {
		// A terminal Next may already have returned the complete aggregate
		// containing both its operation failure and an independent child-Close
		// diagnostic. Once every child/reservation handle is detached, replay
		// that exact result rather than rebuilding an equivalent error tree.
		// Do not apply this to a Next-only validation/operation error: explicit
		// Close must not replay a terminal cause already reported by Next.
		return it.closedResultErr
	}
	// Snapshot the previous child handoff before this retry mutates nested
	// wrappers. Once the child detaches, only the completing attempt's durable
	// diagnostic belongs in closeErr; a failed earlier attempt and a synthetic
	// cleanup-state probe panic must not become permanent validator history.
	childWasAttachedAtCloseStart := it.inner != nil
	// LocalGroup's completed source Close diagnostic is intentionally replayed
	// by explicit Close even when terminal Next also returned that cause. Keep
	// this provenance before consuming its one-shot Next handoff below, but
	// persist it only when the handoff already exposes completed Close history;
	// a pending read/cleanup attempt alone is not durable replayable history.
	localGroupNextHandoff := hasLocalGroupNextCloseHandoff(it.inner)
	priorPendingChildErr := it.pendingChildErr
	priorPendingAttemptDiagnostic := tableIteratorPendingCloseAttemptDiagnostic(it.inner)
	// A validator can retain its own failed child-Close result in closeErr
	// while the child remains attached. That cached result is a retry attempt,
	// not completed history. Snapshot it separately from the descendant's
	// attempt so a successful retry can retire the validator-owned copy even
	// when the child itself reports no remaining pending attempt.
	var priorOwnCloseAttempt error
	if it.inner != nil {
		priorOwnCloseAttempt = removeTableIteratorRetryAttemptCause(
			it.closeErr, tableIteratorCompletedCloseDiagnostic(it.inner),
		)
		priorOwnCloseAttempt = removeTableIteratorCleanupStateProbeError(priorOwnCloseAttempt)
	}
	// Snapshot completed history before retrying too. A composed descendant
	// may have copied the probe-panic handoff into its completed cache while
	// still pending; that cache entry is attempt-local, not durable history.
	priorCompletedChildDiagnostic := tableIteratorCompletedCloseDiagnostic(it.inner)
	// Capture the operation-only cause before child Close can detach its
	// diagnostic owner. terminalErr may be a joined Next+Close aggregate;
	// subtracting that whole value later would also erase the independent
	// leaf Close failure that explicit Close must continue to report.
	stableTerminalCauseAtCloseStart := tableIteratorStableTerminalError(it.inner)
	cleanupPendingAtCloseStart := false
	var cleanupStateErrAtCloseStart error
	// LocalGroup is the semantic owner of its Next-triggered descendant
	// handoff and performs the cleanup-state probe at its own Close boundary.
	// Probing the same transparent chain here makes a one-shot/panicking leaf
	// callback run twice during one public Close. Let LocalGroup capture and
	// publish that probe result instead of observing it again at the validator.
	// A descendant probe panic is already a conservative pending-state
	// observation for the preceding Close boundary. Re-entering that callback
	// before the retry would consume a one-shot panic and then the child Close
	// would probe again after retry, producing two observations for one retry.
	priorCleanupProbePanicked := errors.Is(priorPendingAttemptDiagnostic, errTableIteratorCleanupStateProbePanicked) ||
		errors.Is(priorPendingChildErr, errTableIteratorCleanupStateProbePanicked)
	if !tableIteratorHasLocalGroupCleanupProbeOwner(it.inner) && !priorCleanupProbePanicked {
		cleanupPendingAtCloseStart, cleanupStateErrAtCloseStart = tableIteratorCleanupPendingSafely(it.inner)
	}
	localGroupCloseHistoryMustReplay := it.localGroupCloseHistoryMustReplay ||
		// Only a fully completed LocalGroup Close snapshot is replayable after
		// EOF. A descendant can cache a diagnostic from an attempted Close while
		// cleanup remains pending; that is a retry handoff, not completed history.
		// In particular, a source-read failure followed by failed cleanup must
		// not be reclassified as replayable merely because a wrapper cached the
		// failed attempt in its completed-diagnostic slot.
		(localGroupNextHandoff && priorCompletedChildDiagnostic != nil &&
			stableTerminalCauseAtCloseStart == nil && !cleanupPendingAtCloseStart &&
			cleanupStateErrAtCloseStart == nil)
	if localGroupCloseHistoryMustReplay {
		it.localGroupCloseHistoryMustReplay = true
	}
	// The child chain can detach after a successful Close retry. In that
	// case its stable-terminal accessor no longer has an owner to query, but
	// this validator still retains the operation-only terminalErr that Next
	// already published. Use that durable snapshot when reconciling Close
	// history; otherwise the already-reported source/read failure can leak
	// back out of closeErr on the retry. Do not use the fallback for the
	// semantic LocalGroup EOF case, whose completed Close history is
	// intentionally replayable, or for a Close-only terminal diagnostic.
	stableTerminalCauseForClose := stableTerminalCauseAtCloseStart
	if stableTerminalCauseForClose == nil &&
		it.terminalErrReportedToClose &&
		!localGroupCloseHistoryMustReplay &&
		!it.completedCloseOnlyReportedToClose {
		stableTerminalCauseForClose = it.terminalErr
	}
	priorPendingDiagnostic := joinTableIteratorCloseErrors(priorPendingChildErr, priorPendingAttemptDiagnostic)
	wasNextClose := it.closeAttemptedFromNext
	it.closeAttemptedFromNext = false
	// The first caller-driven Close after terminal Next consumes this
	// validator's own skip boundary below without entering the child. Keep
	// descendant provenance intact so a semantic owner such as fused Distinct
	// retains its one-shot boundary for the following caller Close.
	// A cleanup-only EOF with no nested validating owner is different: Next
	// has already returned the cleanup failure to the caller, so this first
	// explicit Close is the retry itself. A nested validator retains its own
	// caller-visible boundary and must still publish before its child retries.
	fusedCloseHandoff := false
	fusedCleanupOnlyEOF := false
	// Capture the diagnostic before consuming a LocalGroup Next-close marker.
	// The marker gates access to the semantic owner's retained source Close
	// error; clearing it first would leave only the generic deferred sentinel.
	var fusedCleanupDiagnostic error
	nestedValidatorHandoff := false
	switch child := it.inner.(type) {
	case *filterThenProjectDistinctTableIterator, *filterProjectDistinctTableIterator:
		var pendingErr error
		var skip bool
		var inner TableRowIterator
		switch fused := child.(type) {
		case *filterThenProjectDistinctTableIterator:
			pendingErr, skip, inner = fused.pendingChildErr, fused.skipChildCloseOnce, fused.inner
		case *filterProjectDistinctTableIterator:
			pendingErr, skip, inner = fused.pendingChildErr, fused.skipChildCloseOnce, fused.inner
		}
		var cleanupOnly joinCleanupOnlyError
		var deferredCleanup tableIteratorDeferredCleanupError
		cleanupCause := error(nil)
		if errors.As(pendingErr, &cleanupOnly) {
			cleanupCause = cleanupOnly.err
		}
		cleanupDiagnostic := tableIteratorPendingCloseDiagnostic(inner)
		// Snapshot the fused owner's complete descendant diagnostic for every
		// one-shot handoff, not only the cleanup-only EOF case below. A real
		// Source.Close failure makes hasNonCleanupCause true and therefore skips
		// that narrower branch, but the first public Close must still publish
		// the already-attempted failure without retrying the source.
		fusedCleanupDiagnostic = tableIteratorPendingCloseDiagnostic(child)
		// The fused wrapper may expose only a synthetic retained-resource
		// marker while LocalGroup has already recorded the concrete descendant
		// Close failure in its completed-child/handoff channels. Preserve that
		// semantic cleanup diagnostic for the first public Close; otherwise
		// this boundary reports only the generic marker and hides the cause that
		// explains why the next Close must retry.
		if group := tableIteratorLocalGroupFromTransparentChain(inner); group != nil &&
			hasLocalGroupNextCloseHandoff(group) {
			groupCleanupDiagnostic := joinTableIteratorCloseErrors(
				group.closeErr, group.completedChildCloseErr,
				group.completedEqualityCloseErr, group.pendingChildErr,
				group.pendingCloseHandoffErr,
				tableIteratorCompletedCloseDiagnostic(group.inner),
				tableIteratorPendingCloseDiagnostic(group.inner),
			)
			// These channels are explicit LocalGroup/child Close snapshots.
			// Do not subtract the child's stable terminal value here: a
			// validator can retain the concrete Close diagnostic in that value
			// alongside the read cause, and the subtraction would erase the
			// very cleanup message this caller boundary must publish. The
			// public validator filters its already-reported terminal cause
			// from the combined diagnostic below.
			// The fused pending channel may contain only a synthetic deferred
			// marker. Preserve the semantic owner's concrete cleanup diagnostic
			// as a separate branch; appendTableIteratorCloseError can consider
			// two unrelated errors equivalent through the shared retained-resource
			// sentinel and accidentally erase the useful leaf message.
			fusedCleanupDiagnostic = errors.Join(fusedCleanupDiagnostic, groupCleanupDiagnostic)
		}
		hasNonCleanupCause := removeTableIteratorCloseCause(cleanupCause, cleanupDiagnostic) != nil
		// A Validator immediately below a deferred adapter is not always an
		// independent EOF handoff. In the Group -> Filter -> Project -> Distinct
		// pipeline it wraps LocalGroup's source and retains the concrete source
		// Close failure already returned by Next; the fused owner's first public
		// Close must advance that retry. Preserve the extra publication boundary
		// only when the nested Validator itself carries a cleanup-only/deferred
		// handoff of its own.
		nestedValidator := tableIteratorNestedValidatingChild(inner)
		if nestedValidator != nil {
			var nestedCleanupOnly joinCleanupOnlyError
			var nestedDeferred tableIteratorDeferredCleanupError
			// The error wrapper alone does not establish an independent
			// caller-visible boundary: joinCleanupOnlyError can wrap a concrete
			// source Close failure that this fused owner must retry now. Preserve
			// the nested boundary when its own one-shot deferral is armed, or when
			// its retained cause consists exclusively of synthetic deferred
			// markers. Concrete source Close failures do not qualify solely because
			// they are wrapped as cleanup-only.
			nestedValidatorHandoff = (nestedValidator.skipChildCloseOnce &&
				(errors.As(nestedValidator.pendingChildErr, &nestedCleanupOnly) ||
					errors.As(nestedValidator.pendingChildErr, &nestedDeferred))) ||
				isOnlyTableIteratorCleanupHandoffError(nestedValidator.pendingChildErr)
			// A validator between the deferred adapter and LocalGroup is a
			// transparent layer of that same semantic handoff, not another
			// caller-visible retry boundary. Preserving its one-shot marker here
			// makes the second public Close stop at the validator again instead
			// of reaching LocalGroup's retained source Close. LocalGroup's own
			// marker is authoritative for this chain.
			if _, ok := tableIteratorLocalGroupFromDeferredPipeline(inner); ok {
				// The fused owner may already have consumed LocalGroup's
				// one-shot Next marker while publishing cleanup-only EOF.
				// The nested validator is still a transparent source adapter
				// in that semantic LocalGroup chain; its stale per-child
				// marker must not add a second caller-visible Close boundary.
				nestedValidatorHandoff = false
			}
		}
		fusedCleanupOnlyEOF = (errors.As(pendingErr, &cleanupOnly) || errors.As(pendingErr, &deferredCleanup)) &&
			skip && !nestedValidatorHandoff && !hasNonCleanupCause &&
			tableIteratorStableTerminalError(inner) == nil && !localGroupNextHandoff
		if fusedCleanupOnlyEOF {
			switch fused := child.(type) {
			case *filterThenProjectDistinctTableIterator:
				fused.skipChildCloseOnce = false
			case *filterProjectDistinctTableIterator:
				fused.skipChildCloseOnce = false
			}
			consumeLocalGroupNextCloseHandoff(inner)
			clearTableIteratorCloseAttemptedFromNext(inner)
		}
		fusedCloseHandoff = fusedCleanupOnlyEOF || skip
	}
	if !wasNextClose && !it.skipChildCloseOnce && (!fusedCloseHandoff || it.fusedCloseHandoffPublished) &&
		(!hasLocalGroupNextCloseHandoff(it.inner) || (fusedCloseHandoff && it.fusedCloseHandoffPublished)) &&
		(it.terminalErr != nil || it.pendingChildErr != nil || hasTableIteratorCloseAttempted(it.inner)) {
		// A later explicit Close is a fresh retry boundary. Preserve a
		// LocalGroup-owned EOF handoff for its first caller Close; otherwise
		// clear descendant provenance so the retained cleanup owner is reached.
		clearTableIteratorCloseAttemptedFromNext(it.inner)
	}
	// Explicit Close is a fresh cleanup attempt. A previous snapshot may contain
	// an attempt-local child failure that this call is about to repair.
	it.closedResultErr = nil
	it.closedResultFromClose = false
	if !it.closed {
		_, it.closedResultIgnoresContext = it.inner.(interface {
			tableIteratorClosedResultIgnoresContext()
		})
		it.closed = true
		it.pendingRow = Value{}
		it.hasPendingRow = false
		it.pendingRowNormalized = false
		it.columns = nil
		it.columnIndexes = nil
	}
	retryReturnedRowRelease := it.pendingRowReleaseErr != nil && it.returnedRowReservation != nil
	it.pendingRowReleaseErr = nil
	if err := it.releasePublishedRowReservation(); err != nil {
		it.pendingRowReleaseErr = err
	}
	if it.pendingRowReservation != nil {
		if err := it.pendingRowReservation.Release(); err != nil {
			it.pendingRowReleaseErr = errors.Join(it.pendingRowReleaseErr, fmt.Errorf("Table iterator pending row release: %w", err))
		} else {
			it.pendingRowReservation = nil
		}
	}
	// Close ends the cursor's borrow but does not reclaim a row that has
	// already escaped to the caller. Detach its charge, except when a previous
	// failed same-context advance left an explicit refund obligation to retry.
	if it.returnedRowReservation != nil {
		if retryReturnedRowRelease {
			if err := it.returnedRowReservation.Release(); err != nil {
				it.pendingRowReleaseErr = errors.Join(it.pendingRowReleaseErr, fmt.Errorf("Table iterator returned row release: %w", err))
			} else {
				it.returnedRowReservation = nil
			}
		} else {
			it.returnedRowReservation.Detach()
			it.returnedRowReservation = nil
		}
	}
	it.indexReleaseErr = nil
	// The schema index is independent of the published row. Always attempt
	// its refund after the published-row/descendant cleanup, even if either
	// earlier refund failed, so each reservation can recover independently.
	if it.indexReservation != nil {
		if err := it.indexReservation.Release(); err != nil {
			it.indexReleaseErr = fmt.Errorf("Table iterator schema index release: %w", err)
		} else {
			it.indexReservation = nil
		}
	}
	fusedEOFCleanupRetry := fusedCleanupOnlyEOF && fusedCloseHandoff &&
		!it.fusedCloseHandoffPublished && it.terminalErr == nil
	if fusedCloseHandoff && !it.fusedCloseHandoffPublished && !fusedEOFCleanupRetry {
		// Surface the Next-owned cleanup attempt without entering the fused
		// child. This first caller boundary is diagnostic publication only;
		// the following explicit Close performs the actual cleanup retry.
		it.fusedCloseHandoffPublished = true
		it.terminalErrReportedToClose = it.terminalErr != nil
		// Consume the outer validator's own one-shot boundary now. The fused
		// owner's independent marker remains set for the next public Close.
		it.skipChildCloseOnce = false
		// Keep the fused snapshot and the deferred-owner diagnostic as
		// separate contextual branches. appendTableIteratorCloseError may
		// collapse wrappers that share the broad retained-resource sentinel;
		// doing so here can discard the semantic owner's more useful
		// "pipeline cleanup remains pending" message before it reaches the
		// caller. This is a publication boundary, not a retry-history merge.
		diagnostic := errors.Join(
			tableIteratorDeferredCleanupDiagnostic(it.inner), fusedCleanupDiagnostic,
		)
		// The public validator already reports the stable Next failure.
		// Publish only the independent cleanup diagnostic at this Close
		// boundary; replaying the read cause here masks the pending cleanup
		// failure that the caller needs in order to understand the handoff.
		// The source-read terminal cause was already returned by Next. The
		// first explicit Close publishes only the independent pending cleanup
		// handoff; retaining the read cause here makes callers observe the
		// terminal error again instead of the retryable Close failure.
		diagnostic = removeTableIteratorCloseCause(diagnostic, it.terminalErr)
		it.pendingChildErr = removeTableIteratorCloseCause(it.pendingChildErr, it.terminalErr)
		// The pre-Close probe above already established the descendant
		// state for this publication boundary. Reuse its result rather than
		// re-entering a potentially panicking user cleanup-state callback.
		pending, stateErr := cleanupPendingAtCloseStart, cleanupStateErrAtCloseStart
		diagnostic = appendTableIteratorCloseError(diagnostic, stateErr)
		if diagnostic == nil && pending {
			diagnostic = tableIteratorDeferredCleanupError{}
		}
		it.pendingChildErr = errors.Join(it.pendingChildErr, diagnostic)
	} else if fusedCloseHandoff {
		// Either a prior caller Close surfaced this handoff, or a cleanup-only
		// EOF was already returned by Next. In both cases this caller boundary
		// is now allowed to advance the retained child cleanup.
		it.fusedCloseHandoffPublished = false
		// This retry consumes the outer validator's one-shot boundary as well
		// as the fused owner's handoff. Leaving skipChildCloseOnce armed here
		// would make the next Close spend another call clearing this already
		// consumed boundary instead of retrying a still-pending child cleanup.
		it.skipChildCloseOnce = false
		// The first public Close already surfaced the Next-owned attempt.
		// This subsequent public Close is the retry boundary: consume all
		// descendant provenance and the fused snapshot together so nested
		// deferred/validating wrappers cannot add another synthetic Close.
		switch child := it.inner.(type) {
		case *filterThenProjectDistinctTableIterator:
			child.skipChildCloseOnce = false
		case *filterProjectDistinctTableIterator:
			child.skipChildCloseOnce = false
		}
		// A nested validator carries an independent caller-visible
		// handoff. Let the fused Close consume that boundary before an
		// ancestor clears the nested validator's marker.
		if !nestedValidatorHandoff {
			// The fused owner is now advancing the retry after the public
			// validator already published the source-Next failure boundary.
			// Consume LocalGroup's matching Next-owned marker as part of this
			// same retry; otherwise fused.Close would spend another caller
			// boundary merely publishing that marker without reaching Source.Close.
			consumeLocalGroupNextCloseHandoff(it.inner)
			clearTableIteratorCloseAttemptedFromNext(it.inner)
		}
		it.pendingChildErr = closeTableIteratorOnceAttemptWithNestedStats(&it.inner, &it.closeErr)
	} else if it.skipChildCloseOnce && hasLocalGroupNextCloseHandoff(it.inner) {
		// A nested LocalGroup has already attempted source Close while Next
		// was unwinding. The first caller-issued Close must publish that
		// attempt's diagnostic, not enter the child chain: fused Distinct's
		// Close is itself a retry boundary and would otherwise advance the
		// source a second time in this same caller operation.
		it.skipChildCloseOnce = false
		diagnostic := tableIteratorPendingCloseDiagnostic(it.inner)
		if localGroupCloseHistoryMustReplay {
			diagnostic = appendTableIteratorCloseError(diagnostic, tableIteratorCompletedCloseDiagnostic(it.inner))
		}
		// Reuse the pre-Close ownership probe. A nested probe may panic
		// once and recover on a second call; probing again in this same Close
		// boundary would erase the first diagnostic and duplicate user code.
		pending, stateErr := cleanupPendingAtCloseStart, cleanupStateErrAtCloseStart
		if pending || stateErr != nil {
			it.pendingChildErr = errors.Join(
				diagnostic,
				stateErr,
				tableIteratorDeferredCleanupError{},
			)
		} else {
			it.pendingChildErr = diagnostic
		}
		// This validator boundary and the LocalGroup semantic handoff describe
		// the same Next-owned attempt. Consume only the LocalGroup marker here;
		// do not enter the child chain until the next caller-issued Close.
		consumeLocalGroupNextCloseHandoff(it.inner)
	} else if it.skipChildCloseOnce {
		it.skipChildCloseOnce = false
		// This validator consumes only its own published handoff. Preserve
		// descendant provenance: a semantic owner such as fused Distinct may
		// have published a separate one-shot boundary that belongs to the next
		// caller Close. That later Close clears the full chain before retrying.
	} else {
		// Capture cleanup-only diagnostics from nested operator wrappers
		// before a completed child is detached. The validating iterator is
		// commonly the public root, so using the plain close helper here
		// would otherwise discard Window/Filter/Project source CloseError.
		it.pendingChildErr = closeTableIteratorOnceAttemptWithNestedStats(&it.inner, &it.closeErr)
	}
	// A child can finish an independent leaf Close while retaining a
	// sibling reservation refund. Capture the post-attempt completed channel
	// before a later retry detaches that child; the live pending-attempt
	// channel is excluded by the accessor and must not become durable history.
	if it.inner != nil {
		completedAfterClose := tableIteratorCompletedCloseDiagnostic(it.inner)
		completedAfterClose = removeTableIteratorRetryAttemptCause(
			completedAfterClose,
			tableIteratorPendingCloseAttemptDiagnostic(it.inner),
		)
		// A composed child may mirror the validator's previously published
		// pending handoff into its completed cache during this Close attempt.
		// Exclude that exact pre-retry handoff before caching the post-Close
		// snapshot; otherwise a successful child retry can still replay the
		// stale pending marker through closeErr.
		completedAfterClose = removeTableIteratorRetryAttemptCause(
			completedAfterClose, priorPendingChildErr,
		)
		completedAfterClose = removeTableIteratorCleanupStateProbeError(completedAfterClose)
		it.closeErr = appendTableIteratorCloseError(it.closeErr, completedAfterClose)
	}
	// A deferred Next-triggered cleanup marker is attempt-local. Once the
	// child has relinquished its ownership chain, any completed Close
	// diagnostic is already retained in closeErr/terminalErr; keeping the
	// marker would replay a stale cleanup-only error after a successful retry.
	if it.inner == nil {
		it.pendingChildErr = nil
		if childWasAttachedAtCloseStart {
			// The child has now relinquished its ownership. Reconcile the
			// attempt that was pending at Close entry before preserving the
			// completing retry's independent Close diagnostic.
			// The prior public handoff can contain both a retryable refund
			// failure and a completed leaf Close diagnostic. Only the child's
			// attempt-local snapshot is eligible for retirement here; removing
			// the full handoff would erase the stable leaf cause when the refund
			// succeeds on this retry.
			it.closeErr = removeTableIteratorRetryAttemptCause(it.closeErr, priorPendingAttemptDiagnostic)
			// Retire the validator's own cached failed Close result as well.
			// The descendant attempt snapshot above does not include this
			// wrapper-owned copy, so leaving it in closeErr would replay a
			// resolved "cleanup remains pending" error after child detachment.
			it.closeErr = removeTableIteratorRetryAttemptCause(it.closeErr, priorOwnCloseAttempt)
			// The validator may have copied its own published handoff into
			// closeErr when the child was still pending. Once the child detaches,
			// that handoff is resolved just like the descendant attempt snapshot.
			// Retire the validator-owned pending channel too; durable child Close
			// history is restored from priorCompletedChildDiagnostic below.
			it.closeErr = removeTableIteratorRetryAttemptCause(it.closeErr, priorPendingChildErr)
			it.closeErr = removeTableIteratorCleanupStateProbeError(it.closeErr)
			// Some composed owners detach their leaf after the first Close
			// while retaining its permanent diagnostic in a completed-history
			// channel. The successful refund retry can then return nil from
			// child.Close, so capture that pre-retry completed snapshot before
			// the final owner reference disappears. Exclude attempt-local
			// handoff causes; they are not durable Close history.
			completed := removeTableIteratorRetryAttemptCause(
				priorCompletedChildDiagnostic, priorPendingAttemptDiagnostic,
			)
			// The validator's published pending-child handoff can also be
			// mirrored in a composed child's completed-diagnostic snapshot.
			// It remains attempt-local until this retry detaches the child;
			// do not promote that same handoff into durable Close history.
			completed = removeTableIteratorRetryAttemptCause(completed, priorPendingChildErr)
			completed = removeTableIteratorCleanupStateProbeError(completed)
			it.closeErr = appendTableIteratorCloseError(it.closeErr, completed)
		}
		// A synthetic nil-but-pending marker belongs to the failed attempt,
		// not to completed Close history. Once the child is detached by a
		// successful retry, remove any copy that an earlier owner boundary
		// may have cached alongside the child diagnostic.
		var deferred tableIteratorDeferredCleanupError
		if errors.As(it.closeErr, &deferred) {
			it.closeErr = removeTableIteratorCloseCause(it.closeErr, deferred)
		}
	}
	// A cleanup-state probe panic makes the published handoff attempt-local.
	// Once a later Close completes that handoff, remember its exact cause
	// separately: composed descendants can retain the same aggregate in their
	// completed cache even after their live pending/attempt channels are clear.
	// Filter it from completed-history snapshots without touching diagnostics
	// that were completed before this retry boundary.
	if childWasAttachedAtCloseStart && priorPendingDiagnostic != nil &&
		errors.Is(priorPendingDiagnostic, errTableIteratorCleanupStateProbePanicked) &&
		tableIteratorPendingCloseAttemptDiagnostic(it.inner) == nil {
		// The public child wrapper may remain attached after its own source
		// owner has detached. Retire both the published handoff and any
		// completed-cache copy that existed before this retry: a probe panic
		// makes that entire pre-retry snapshot attempt-local. Diagnostics
		// created by the completing Close are not part of these snapshots.
		it.completedCloseHandoffErr = appendTableIteratorCloseError(
			it.completedCloseHandoffErr, priorPendingDiagnostic,
		)
		it.completedCloseHandoffErr = appendTableIteratorCloseError(
			it.completedCloseHandoffErr, priorCompletedChildDiagnostic,
		)
		// The completed-history accessor exclusion above is not enough: this
		// validator may already have copied the same pre-retry snapshot into
		// its direct Close result channels. Retire only that exact snapshot
		// from both caches. Diagnostics produced by the completing retry are
		// newer than the snapshot and remain observable.
		it.closeErr = removeTableIteratorCloseCause(it.closeErr, priorCompletedChildDiagnostic)
		it.pendingChildErr = removeTableIteratorCloseCause(it.pendingChildErr, priorCompletedChildDiagnostic)
	}
	// The same completed child Close cause can be retained in closeErr
	// and replayed through pendingChildErr by nested wrappers. Keep it in
	// only one channel so EOF Next and closed Next expose it exactly once.
	it.pendingChildErr = removeTableIteratorCloseCause(it.pendingChildErr, it.closeErr)
	closeTerminalErr := it.terminalErr
	if it.terminalErrReportedToClose && !localGroupCloseHistoryMustReplay {
		closeTerminalErr = nil
		// Keep independently completed child Close history separate from the
		// terminal aggregate. The same leaf error may have been returned by
		// Next and recorded as completed cleanup; remove the terminal result
		// from this validator's replay channel, then restore only the completed
		// snapshot captured before this retry.
		completedChildHistory := removeTableIteratorRetryAttemptCause(
			priorCompletedChildDiagnostic, priorPendingAttemptDiagnostic,
		)
		// A composed child may mirror the validator's published pending
		// handoff in its completed channel. Retire that attempt-local copy
		// when restoring history after the child has detached.
		completedChildHistory = removeTableIteratorRetryAttemptCause(completedChildHistory, priorPendingChildErr)
		completedChildHistory = removeTableIteratorCleanupStateProbeError(completedChildHistory)
		// A composed child may classify its stable Next terminal cause as
		// completed child history so that it survives detachment. At this
		// public validator boundary that same operation error has already
		// been returned by Next; it is not an independent Close diagnostic.
		// Filter it before restoring completed history, while preserving any
		// distinct leaf Close error recorded alongside the terminal cause.
		if !localGroupCloseHistoryMustReplay {
			completedChildHistory = removeTableIteratorCloseCause(
				completedChildHistory, stableTerminalCauseForClose,
			)
		}
		if it.completedCloseOnlyReportedToClose {
			completedChildHistory = removeTableIteratorCloseCause(
				completedChildHistory, it.terminalErr,
			)
			it.closeErr = removeTableIteratorCloseCause(it.closeErr, it.terminalErr)
			it.pendingChildErr = removeTableIteratorCloseCause(it.pendingChildErr, it.terminalErr)
		}
		// Remove only the stable operation cause. terminalErr itself can be a
		// joined Next+Close aggregate; using it as the exclusion would also
		// remove a distinct completed leaf Close error from these channels.
		if sameTableIteratorCloseCauses(it.closeErr, stableTerminalCauseForClose) {
			it.closeErr = nil
		} else {
			it.closeErr = removeTableIteratorCloseCause(it.closeErr, stableTerminalCauseForClose)
		}
		if sameTableIteratorCloseCauses(it.pendingChildErr, stableTerminalCauseForClose) {
			it.pendingChildErr = nil
		} else {
			it.pendingChildErr = removeTableIteratorCloseCause(it.pendingChildErr, stableTerminalCauseForClose)
		}
		// FillUp excludes a Next-reported completed source Close from the
		// completed-history accessor; independent leaf Close history survives.
		it.closeErr = appendTableIteratorCloseError(it.closeErr, completedChildHistory)
	}
	if localGroupCloseHistoryMustReplay {
		// LocalGroup deliberately retains a completed EOF source-Close result
		// for the caller's explicit Close, even when EOF Next already published
		// the same cause. Preserve the pre-retry completed snapshot here too:
		// the child may already be detached, in which case Close itself has no
		// live owner left from which to reconstruct that diagnostic.
		completedLocalGroupHistory := removeTableIteratorRetryAttemptCause(
			priorCompletedChildDiagnostic, priorPendingAttemptDiagnostic,
		)
		completedLocalGroupHistory = removeTableIteratorCleanupStateProbeError(
			completedLocalGroupHistory,
		)
		// The completed snapshot may retain the original read+Close aggregate.
		// Next has already published the stable read cause; only the independent
		// source cleanup diagnostic belongs in this explicit Close replay.
		completedLocalGroupHistory = removeTableIteratorCloseCause(
			completedLocalGroupHistory, stableTerminalCauseForClose,
		)
		it.closeErr = appendTableIteratorCloseError(it.closeErr, completedLocalGroupHistory)
	}
	// A Next-triggered LocalGroup cleanup can finish and detach its complete
	// source chain before the public validator reaches Close. In that case the
	// ordinary child snapshots above are empty, and localGroupCloseHistoryMustReplay
	// may not have been armed because the detached diagnostic also contains the
	// stable read failure. The validator retained the semantic owner explicitly
	// at terminal Next; publish its completed Close history at this boundary
	// rather than silently returning nil after the child has disappeared.
	if group := it.semanticLocalGroupAtTerminal; group != nil {
		// The semantic owner's Close channels are independent of its live
		// resource handles. A zero-byte reservation token or a completed
		// Equality checkpoint may remain allocated after the source has
		// detached; neither makes an already-published leaf Close error
		// transient. Merge the retained diagnostic unconditionally. The
		// current Close attempt still reports any outstanding retry failure
		// through pendingChildErr below.
		semanticCloseHistory := joinTableIteratorCloseErrors(
			group.closeErr,
			group.completedChildCloseErr,
			group.completedEqualityCloseErr,
		)
		it.closeErr = errors.Join(it.closeErr, semanticCloseHistory)
	}
	aggregate := aggregateTableIteratorClosedResult(
		closeTerminalErr,
		it.closeErr,
		it.pendingChildErr,
		errors.Join(it.indexReleaseErr, it.pendingRowReleaseErr),
	)
	result := cacheTableIteratorResult(&it.closedResultErr, aggregate)
	if result != nil {
		it.closedResultFromClose = true
	}
	return result
}

type filterTableIterator struct {
	inner                              TableRowIterator
	predicate                          Value
	index                              int
	pendingCallbackArgumentCharged     bool
	pendingCallbackContext             *EvaluationContext
	pendingCallbackArgumentReservation *retainedByteReservation
	callbackArgumentReservations       []*retainedByteReservation
	pendingRow                         Value
	hasPendingRow                      bool
	pendingKeep                        bool
	hasPendingKeep                     bool
	pendingSourceRowOwned              bool
	publishedRowOwned                  bool
	retryableNextErr                   bool
	closeErr                           error
	terminalErr                        error
	pendingChildErr                    error
	closedResultErr                    error
	closed                             bool
}

func (it *filterTableIterator) tableIteratorHasPendingOutput() bool {
	if it == nil || it.closed || it.inner == nil {
		return false
	}
	return tableIteratorHasPendingOutput(it.inner)
}

func (it *filterTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	return it.next(context, false)
}

// nextOwned lets semantic owners such as streaming Group take responsibility
// for the Filter's source row and EOF cleanup boundary.
func (it *filterTableIterator) nextOwned(context *EvaluationContext) (Value, bool, error) {
	return it.next(context, true)
}

func (it *filterTableIterator) next(context *EvaluationContext, ownSource bool) (Value, bool, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	// Pending/closed diagnostics take precedence over caller cancellation.
	if it.closed {
		err, _ := tableIteratorClosedNextResult(context, true, it.terminalErr, it.closeErr, it.pendingChildErr, nil, &it.closedResultErr)
		return Value{}, false, err
	}
	if err := transferTableIteratorCallbackReservations(it.callbackArgumentReservations, context); err != nil {
		// A failed ownership handoff leaves every reservation attached to its
		// original context. Preserve the iterator checkpoint even when the
		// admission error is a byte-budget limit rather than cancellation.
		it.retryableNextErr = true
		return Value{}, false, err
	}
	if it.pendingCallbackArgumentReservation != nil {
		if err := it.pendingCallbackArgumentReservation.Transfer(context); err != nil {
			// Transfer is atomic: on admission failure the token and its
			// original owner remain intact for a later context to retry.
			it.retryableNextErr = true
			return Value{}, false, err
		}
		it.pendingCallbackContext = context
	}
	if err := context.HostContext().Err(); err != nil {
		// A prior transient child Next failure can leave retryable state below
		// this filter without publishing a row to the filter itself (for
		// example, an upstream working-set reservation failure). Preserve that
		// child checkpoint across cancellation just as the fused filter does.
		// A fresh filter with no pending work and no retryable child failure can
		// still terminate and release its already-open source chain.
		if !it.hasPendingRow && !it.hasPendingKeep && !it.pendingCallbackArgumentCharged &&
			!it.retryableNextErr && !tableIteratorHasRetryableNextError(it.inner) {
			return Value{}, false, it.finish(err)
		}
		return Value{}, false, err
	}
	// A healthy context begins a new attempt. Any transient failure below
	// re-arms this marker before returning to the caller.
	it.retryableNextErr = false

	for {
		// Admit the callback tuple before asking the source for another row.
		// If this fails, no source schema/row budget has been consumed yet.
		if !it.hasPendingKeep && !it.pendingCallbackArgumentCharged {
			reservation := newRetainedByteReservation(context)
			if err := reservation.Reserve(int64(unsafe.Sizeof(Value{}))); err != nil {
				// No source row or predicate decision has been consumed. A
				// larger-budget EvaluationContext must be able to retry this
				// admission even if an intervening call uses a canceled context.
				it.retryableNextErr = true
				return Value{}, false, fmt.Errorf("Table.SelectRows predicate arguments: %w", err)
			}
			it.pendingCallbackArgumentReservation = reservation
			it.pendingCallbackArgumentCharged = true
			it.pendingCallbackContext = context
		}
		if !it.hasPendingRow {
			var row Value
			var ok bool
			var err error
			if ownSource {
				row, ok, err = invokeTableIteratorNextOwned(it.inner, context)
			} else {
				row, ok, err = invokeTableIteratorNext(it.inner, context)
			}
			if err != nil {
				if refundErr := it.releasePendingCallbackArgument(); refundErr != nil {
					err = errors.Join(err, refundErr)
				}
				if ownSource && tableIteratorStableTerminalError(it.inner) == nil {
					completedCloseErr := tableIteratorCompletedCloseDiagnostic(it.inner)
					if completedCloseErr != nil && removeTableIteratorCloseCause(err, completedCloseErr) == nil {
						// The source has completed this Close attempt and published
						// its diagnostic. Even if it retains a separate cleanup
						// obligation, the owned parent must receive clean EOF and
						// retain the child handle for its own Close boundary.
						_, stateErr := tableIteratorCleanupPendingSafely(it.inner)
						if stateErr == nil {
							it.closeErr = appendTableIteratorCloseError(it.closeErr, completedCloseErr)
							return Value{}, false, nil
						}
					}
				}
				var cleanupOnlyErr joinCleanupOnlyError
				if errors.As(err, &cleanupOnlyErr) || isTransientEvaluationError(err) {
					if isTransientEvaluationError(err) {
						it.retryableNextErr = true
					}
					return Value{}, false, err
				}
				return Value{}, false, it.finish(err)
			}
			if !ok {
				if err := it.releasePendingCallbackArgument(); err != nil {
					return Value{}, false, it.finish(err)
				}
				// EOF is a completed read boundary even when releasing the
				// source reports a permanent Close diagnostic. Mark that result
				// as cleanup-only so a streaming LocalGroup can publish its
				// already accumulated final row before forwarding the diagnostic.
				if closeErr := it.Close(); closeErr != nil {
					if !ownSource {
						return Value{}, false, closeErr
					}
					// The semantic owner will close this already-exhausted Filter
					// at its own EOF boundary. Returning !ok without the error lets
					// it publish its final row first. If cleanup completed during
					// this call, pin the exact result in the durable history slot:
					// Close may otherwise have exposed it only through its
					// attempt-result cache, which an enclosing owner cannot inspect.
					pending, stateErr := tableIteratorCleanupPendingSafely(it)
					if !pending && stateErr == nil {
						it.closeErr = appendTableIteratorCloseError(it.closeErr, closeErr)
						it.closedResultErr = closeErr
					}
				}
				return Value{}, false, nil
			}
			it.pendingRow = row
			it.hasPendingRow = true
			_, it.pendingSourceRowOwned = it.inner.(ownedTableIterator)
			if !ownSource {
				it.pendingSourceRowOwned = false
			}
		}
		// The source may cancel the consumer while producing a row. No user
		// callback has started, so refund the pre-admitted tuple and retry later.
		if err := context.HostContext().Err(); err != nil {
			if refundErr := it.releasePendingCallbackArgument(); refundErr != nil {
				return Value{}, false, errors.Join(err, refundErr)
			}
			return Value{}, false, err
		}
		if !it.hasPendingKeep {
			result, entered, err := invokeTableIteratorCallbackWithEntryPrecharged(it.predicate, it.pendingRow, context, "Table.SelectRows predicate")
			if entered {
				it.callbackArgumentReservations = append(it.callbackArgumentReservations, it.pendingCallbackArgumentReservation)
				it.pendingCallbackArgumentReservation = nil
				it.pendingCallbackArgumentCharged = false
				it.pendingCallbackContext = nil
			} else if refundErr := it.releasePendingCallbackArgument(); refundErr != nil {
				err = errors.Join(err, refundErr)
			}
			if err != nil {
				wrapped := fmt.Errorf("Table.SelectRows row %d: %w", it.index, err)
				if isTransientEvaluationError(err) {
					it.retryableNextErr = true
					return Value{}, false, wrapped
				}
				return Value{}, false, it.finish(wrapped)
			}
			keep, valid := result.Logical()
			if !valid {
				return Value{}, false, it.finish(fmt.Errorf("Table.SelectRows row %d: %w: predicate must return logical", it.index, ErrTypeMismatch))
			}
			it.pendingKeep = keep
			it.hasPendingKeep = true
		}
		if err := context.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
		keep := it.pendingKeep
		row := it.pendingRow
		if it.pendingSourceRowOwned {
			if keep && ownSource {
				it.publishedRowOwned = true
				it.pendingSourceRowOwned = false
			} else {
				if err := releaseOwnedTableIteratorRow(it.inner); err != nil {
					return Value{}, false, fmt.Errorf("Table.SelectRows source row release: %w", err)
				}
				it.pendingSourceRowOwned = false
			}
		}
		it.pendingRow = Value{}
		it.hasPendingRow = false
		it.pendingKeep = false
		it.hasPendingKeep = false
		it.index++
		if keep {
			return row, true, nil
		}
	}
}

func (it *filterTableIterator) releasePublishedRowReservation() error {
	if !it.publishedRowOwned {
		return nil
	}
	if err := releaseOwnedTableIteratorRow(it.inner); err != nil {
		return err
	}
	it.publishedRowOwned = false
	return nil
}

func (it *filterTableIterator) releasePendingCallbackArgument() error {
	if !it.pendingCallbackArgumentCharged {
		return nil
	}
	reservation := it.pendingCallbackArgumentReservation
	if reservation == nil {
		return fmt.Errorf("Table.SelectRows predicate arguments: missing pending reservation owner")
	}
	if err := reservation.Release(); err != nil {
		return fmt.Errorf("Table.SelectRows predicate arguments: temporary callback tuple release failed: %w", err)
	}
	it.pendingCallbackArgumentReservation = nil
	it.pendingCallbackArgumentCharged = false
	it.pendingCallbackContext = nil
	return nil
}

func (it *filterTableIterator) finish(err error) error {
	// The child may already have combined its terminal read failure with an
	// independent Close failure. Capture the stable read cause before Close
	// detaches that child so Filter keeps terminalErr and closeErr separate.
	it.terminalErr = tableIteratorStableTerminalError(it.inner)
	if it.terminalErr == nil {
		it.terminalErr = err
	}
	return it.Close()
}

func (it *filterTableIterator) tableIteratorCleanupPending() bool {
	childPending, childStateErr := tableIteratorCleanupPendingSafely(it.inner)
	// Keep the child owner visible until Close has detached it; a leaf may
	// report no internal cleanup state while still requiring its owner Close.
	return childPending || childStateErr != nil ||
		it.pendingSourceRowOwned || it.publishedRowOwned ||
		it.pendingCallbackArgumentCharged || it.pendingCallbackArgumentReservation != nil ||
		len(it.callbackArgumentReservations) > 0
}

func (it *filterTableIterator) Close() error {
	if !it.closed {
		it.closed = true
		it.pendingRow = Value{}
		it.hasPendingRow = false
		it.pendingKeep = false
		it.hasPendingKeep = false
		it.predicate = Value{}
	}
	releaseErr := it.releasePendingCallbackArgument()
	callbackErr := releaseTableIteratorCallbackReservations(&it.callbackArgumentReservations)
	releaseErr = errors.Join(releaseErr, callbackErr)
	childErr := closeTableIteratorOnceAttemptWithNestedStats(&it.inner, &it.closeErr)
	// Both errors describe this Close attempt. A successful retry must clear
	// the prior pending diagnostic rather than append nil to the old snapshot.
	it.pendingChildErr = joinTableIteratorCloseErrors(releaseErr, childErr)
	if it.inner == nil {
		it.pendingSourceRowOwned = false
		it.publishedRowOwned = false
	}
	aggregate := aggregateTableIteratorClosedResult(it.terminalErr, it.closeErr, it.pendingChildErr, nil)
	return cacheTableIteratorResult(&it.closedResultErr, aggregate)
}

// fusedFilterTableIterator evaluates consecutive SelectRows predicates in
// source order without allocating one iterator wrapper per filter. Per-stage
// indexes preserve the row numbers that nested filter iterators would report.

type fusedFilterTableIterator struct {
	inner                              TableRowIterator
	predicates                         []Value
	indexes                            []int
	stats                              *TableExecutionStats
	nodeIDs                            map[string]string
	callbackArgumentReservations       []*retainedByteReservation
	pendingCallbackArgumentReservation *retainedByteReservation

	// A filter callback can fail transiently after the source iterator has
	// advanced. Retain the row and the first predicate not yet committed.
	pendingRow            Value
	hasPendingRow         bool
	pendingSourceRowOwned bool
	publishedRowOwned     bool
	predicateCursor       int
	pendingKeep           bool
	hasPendingKeep        bool
	retryableNextErr      bool
	closeErr              error
	terminalErr           error
	pendingChildErr       error
	closedResultErr       error
	closed                bool
}

// tableRowsAlreadyNormalized marks Filter as a row-preserving adapter.
// Its source is opened through Table.Iterate, which already validates and
// normalizes each row; a second public validator would only rebuild the same
// schema index after predicate execution and could consume budget after the
// callback has been admitted.

func (*fusedFilterTableIterator) tableRowsAlreadyNormalized() {}

func (it *fusedFilterTableIterator) addOperator(name string, delta TableOperatorStats) {
	if it.stats != nil {
		it.stats.addOperatorAtNode(name, it.nodeIDs[name], delta)
	}
}

func (it *fusedFilterTableIterator) addElapsed(name string, elapsed time.Duration) {
	if it.stats != nil {
		it.stats.addOperatorElapsedAtNode(name, it.nodeIDs[name], elapsed)
	}
}

func (it *fusedFilterTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	return it.next(context, false)
}

func (it *fusedFilterTableIterator) nextOwned(context *EvaluationContext) (Value, bool, error) {
	return it.next(context, true)
}

func (it *fusedFilterTableIterator) next(context *EvaluationContext, ownSource bool) (Value, bool, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	// Pending/closed diagnostics take precedence over caller cancellation.
	if it.closed {
		err, _ := tableIteratorClosedNextResult(context, true, it.terminalErr, it.closeErr, it.pendingChildErr, nil, &it.closedResultErr)
		return Value{}, false, err
	}
	if err := transferTableIteratorCallbackReservations(it.callbackArgumentReservations, context); err != nil {
		if isTransientEvaluationError(err) {
			it.retryableNextErr = true
		}
		return Value{}, false, err
	}
	if it.pendingCallbackArgumentReservation != nil {
		if err := it.pendingCallbackArgumentReservation.Transfer(context); err != nil {
			if isTransientEvaluationError(err) {
				it.retryableNextErr = true
			}
			return Value{}, false, err
		}
	}
	if err := context.HostContext().Err(); err != nil {
		// Match the unfused Filter contract: cancellation before acquiring a
		// source row is terminal for a fresh filter pipeline, so its opened
		// upstream chain must be closed. Preserve any checkpoint already owned
		// by the fused stage or a retryable child.
		if !it.hasPendingRow && !it.hasPendingKeep && !it.retryableNextErr &&
			!tableIteratorHasRetryableNextError(it.inner) {
			return Value{}, false, it.finish(err)
		}
		return Value{}, false, err
	}
	it.retryableNextErr = false

	if stats := it.stats; stats != nil {
		nodeIDs := it.nodeIDs
		started := time.Now()
		defer func() { stats.addOperatorElapsedAtNode("Filter", nodeIDs["Filter"], time.Since(started)) }()
	}
	for {
		// Admit the first predicate's callback tuple before asking the source
		// for a row. Source validators may reserve schema/index bytes while
		// producing that row; a tuple-budget rejection must happen first so a
		// failed admission consumes no upstream budget and invokes no callback.
		if !it.hasPendingRow && it.pendingCallbackArgumentReservation == nil && len(it.predicates) > 0 {
			reservation := newRetainedByteReservation(context)
			if err := reservation.Reserve(int64(unsafe.Sizeof(Value{}))); err != nil {
				if isTransientEvaluationError(err) {
					it.retryableNextErr = true
				}
				return Value{}, false, fmt.Errorf("Table.SelectRows predicate arguments: %w", err)
			}
			it.pendingCallbackArgumentReservation = reservation
		}
		if !it.hasPendingRow {
			var row Value
			var ok bool
			var err error
			if ownSource {
				row, ok, err = invokeTableIteratorNextOwned(it.inner, context)
			} else {
				row, ok, err = invokeTableIteratorNext(it.inner, context)
			}
			if err != nil {
				if releaseErr := it.releasePendingCallbackArgument(); releaseErr != nil {
					err = errors.Join(err, releaseErr)
				}
				if ownSource && tableIteratorStableTerminalError(it.inner) == nil {
					completedCloseErr := tableIteratorCompletedCloseDiagnostic(it.inner)
					if completedCloseErr != nil && removeTableIteratorCloseCause(err, completedCloseErr) == nil {
						pending, stateErr := tableIteratorCleanupPendingSafely(it.inner)
						if !pending && stateErr == nil {
							return Value{}, false, joinCleanupOnlyError{err: completedCloseErr}
						}
					}
				}
				if isTransientEvaluationError(err) {
					it.retryableNextErr = true
					return Value{}, false, err
				}
				return Value{}, false, it.finish(err)
			}
			if !ok {
				if err := it.releasePendingCallbackArgument(); err != nil {
					return Value{}, false, it.finish(err)
				}
				// Match the unfused Filter contract: standalone EOF reports the
				// completed cleanup diagnostic as cleanup-only, while a semantic
				// owner (for example streaming LocalGroup) must publish its final
				// accumulated row before retrieving the retained Close result.
				if closeErr := it.Close(); closeErr != nil && !ownSource {
					return Value{}, false, closeErr
				}
				return Value{}, false, nil
			}
			it.pendingRow = row
			it.hasPendingRow = true
			_, it.pendingSourceRowOwned = it.inner.(ownedTableIterator)
			if !ownSource {
				it.pendingSourceRowOwned = false
			}
			it.predicateCursor = 0
			if it.stats != nil {
				it.addOperator("Filter", TableOperatorStats{RowsIn: 1})
			}
		}
		// Preserve the acquired row across cancellation before predicate execution.
		if err := context.HostContext().Err(); err != nil {
			if releaseErr := it.releasePendingCallbackArgument(); releaseErr != nil {
				return Value{}, false, errors.Join(err, releaseErr)
			}
			return Value{}, false, err
		}
		row := it.pendingRow
		keep := true
		if it.hasPendingKeep {
			keep = it.pendingKeep
		}
		for i := it.predicateCursor; !it.hasPendingKeep && i < len(it.predicates); i++ {
			if it.pendingCallbackArgumentReservation == nil {
				reservation := newRetainedByteReservation(context)
				if err := reservation.Reserve(int64(unsafe.Sizeof(Value{}))); err != nil {
					if isTransientEvaluationError(err) {
						it.retryableNextErr = true
					}
					return Value{}, false, fmt.Errorf("Table.SelectRows predicate arguments: %w", err)
				}
				it.pendingCallbackArgumentReservation = reservation
			}
			restoreCompletion := context.deferPostCancellationForCallback()
			result, entered, invokeErr := invokeTableIteratorCallbackWithEntryPrecharged(it.predicates[i], row, context, "Table.SelectRows predicate")
			if entered {
				it.callbackArgumentReservations = append(it.callbackArgumentReservations, it.pendingCallbackArgumentReservation)
				it.pendingCallbackArgumentReservation = nil
			} else if releaseErr := it.releasePendingCallbackArgument(); releaseErr != nil {
				invokeErr = errors.Join(invokeErr, releaseErr)
			}
			if entered && it.stats != nil {
				it.addOperator("Filter", TableOperatorStats{PredicateEvaluations: 1})
			}
			if invokeErr != nil {
				restoreCompletion()
				wrapped := fmt.Errorf("Table.SelectRows row %d: %w", it.indexes[i], invokeErr)
				if isTransientEvaluationError(invokeErr) {
					it.retryableNextErr = true
					return Value{}, false, wrapped
				}
				return Value{}, false, it.finish(wrapped)
			}
			value, valid := result.Logical()
			if !valid {
				restoreCompletion()
				return Value{}, false, it.finish(fmt.Errorf("Table.SelectRows row %d: %w: predicate must return logical", it.indexes[i], ErrTypeMismatch))
			}
			it.indexes[i]++
			it.predicateCursor = i + 1
			if !value {
				keep = false
				it.pendingKeep = false
				it.hasPendingKeep = true
			} else if i+1 == len(it.predicates) {
				it.pendingKeep = true
				it.hasPendingKeep = true
			}
			restoreCompletion()
			if err := context.HostContext().Err(); err != nil {
				return Value{}, false, err
			}
			if it.hasPendingKeep {
				break
			}
		}
		if !it.hasPendingKeep {
			it.pendingKeep = keep
			it.hasPendingKeep = true
		}
		if err := context.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
		keep = it.pendingKeep
		if it.pendingSourceRowOwned {
			if keep && ownSource {
				it.publishedRowOwned = true
				it.pendingSourceRowOwned = false
			} else {
				if err := releaseOwnedTableIteratorRow(it.inner); err != nil {
					return Value{}, false, fmt.Errorf("Table.SelectRows source row release: %w", err)
				}
				it.pendingSourceRowOwned = false
			}
		}
		it.pendingRow = Value{}
		it.hasPendingRow = false
		it.predicateCursor = 0
		it.pendingKeep = false
		it.hasPendingKeep = false
		if keep {
			if it.stats != nil {
				it.addOperator("Filter", TableOperatorStats{RowsOut: 1})
			}
			return row, true, nil
		}
		if it.stats != nil {
			it.addOperator("Filter", TableOperatorStats{RowsRejected: 1})
		}
	}
}

func (it *fusedFilterTableIterator) releasePublishedRowReservation() error {
	if !it.publishedRowOwned {
		return nil
	}
	if err := releaseOwnedTableIteratorRow(it.inner); err != nil {
		return err
	}
	it.publishedRowOwned = false
	return nil
}

func (it *fusedFilterTableIterator) finish(err error) error {
	it.terminalErr = tableIteratorStableTerminalError(it.inner)
	if it.terminalErr == nil {
		it.terminalErr = err
	}
	return it.Close()
}

func (it *fusedFilterTableIterator) releasePendingCallbackArgument() error {
	if it.pendingCallbackArgumentReservation == nil {
		return nil
	}
	if err := it.pendingCallbackArgumentReservation.Release(); err != nil {
		return fmt.Errorf("Table.SelectRows predicate arguments: temporary callback tuple release failed: %w", err)
	}
	it.pendingCallbackArgumentReservation = nil
	return nil
}

func (it *fusedFilterTableIterator) tableIteratorCleanupPending() bool {
	childPending, childStateErr := tableIteratorCleanupPendingSafely(it.inner)
	// The wrapper owns the child reference until Close detaches it, even when
	// the child's own probe says that it has no internal cleanup work.
	return childPending || childStateErr != nil || it.pendingSourceRowOwned || it.publishedRowOwned ||
		it.pendingCallbackArgumentReservation != nil || len(it.callbackArgumentReservations) > 0
}

func (it *fusedFilterTableIterator) Close() error {
	if !it.closed {
		it.closed = true
		it.pendingRow = Value{}
		it.hasPendingRow = false
		it.predicateCursor = 0
		it.pendingKeep = false
		it.hasPendingKeep = false
		// Callback closures may retain large host environments after Close.
		it.predicates = nil
		it.indexes = nil
		it.stats = nil
		it.nodeIDs = nil
	}
	it.pendingChildErr = closeTableIteratorOnceAttemptWithNestedStats(&it.inner, &it.closeErr)
	pendingCallbackErr := it.releasePendingCallbackArgument()
	callbackErr := releaseTableIteratorCallbackReservations(&it.callbackArgumentReservations)
	callbackErr = errors.Join(pendingCallbackErr, callbackErr)
	if it.inner == nil {
		// Closing the child also releases any row reservation still published
		// through this wrapper, or any source row retained for a pending
		// predicate decision. Do not leave stale ownership markers behind:
		// cleanup-state probes must reflect resources that are still owned.
		it.pendingSourceRowOwned = false
		it.publishedRowOwned = false
	}
	aggregate := aggregateTableIteratorClosedResult(it.terminalErr, it.closeErr, errors.Join(it.pendingChildErr, callbackErr), nil)
	return cacheTableIteratorResult(&it.closedResultErr, aggregate)
}

// projectFilterTableIterator combines a projection immediately followed by
// row filters. Predicates receive the projected record, never hidden source
// columns, preserving the observable semantics of the unfused pipeline.

type projectFilterTableIterator struct {
	inner                        TableRowIterator
	names                        []string
	optionalFields               []bool
	predicates                   []Value
	indexes                      []int
	stats                        *TableExecutionStats
	nodeIDs                      map[string]string
	callbackArgumentReservations []*retainedByteReservation

	pendingRow              Value
	hasPendingRow           bool
	pendingSourceRowOwned   bool
	publishedRowOwned       bool
	pendingProjected        Value
	hasPendingProjected     bool
	pendingProjectionFields []RecordField
	projectionCursor        int
	predicateCursor         int
	pendingKeep             bool
	hasPendingKeep          bool
	closeErr                error
	terminalErr             error
	pendingChildErr         error
	closedResultErr         error
	closed                  bool
	workingSet              *tableWorkingSet
	workingSetReleaseErr    error
}

func (it *projectFilterTableIterator) tableIteratorPreservesSparseOptionalFields() bool {
	return tableIteratorPreservesSparseOptionalFields(it.inner)
}

func (it *projectFilterTableIterator) addOperator(name string, delta TableOperatorStats) {
	if it.stats != nil {
		it.stats.addOperatorAtNode(name, it.nodeIDs[name], delta)
	}
}

func (it *projectFilterTableIterator) addElapsed(name string, elapsed time.Duration) {
	if it.stats != nil {
		it.stats.addOperatorElapsedAtNode(name, it.nodeIDs[name], elapsed)
	}
}

func (it *projectFilterTableIterator) tableIteratorHasPendingOutput() bool {
	if it == nil || it.closed || it.inner == nil {
		return false
	}
	return tableIteratorHasPendingOutput(it.inner)
}

func (it *projectFilterTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	return it.next(context, false)
}

func (it *projectFilterTableIterator) nextOwned(context *EvaluationContext) (Value, bool, error) {
	return it.next(context, true)
}

func (it *projectFilterTableIterator) next(context *EvaluationContext, ownSource bool) (Value, bool, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	// Pending/closed diagnostics take precedence over caller cancellation.
	if it.closed {
		err, _ := tableIteratorClosedNextResult(context, true, it.terminalErr, it.closeErr, it.pendingChildErr, it.workingSetReleaseErr, &it.closedResultErr)
		return Value{}, false, err
	}
	if err := transferTableIteratorCallbackReservations(it.callbackArgumentReservations, context); err != nil {
		return Value{}, false, err
	}
	if err := context.HostContext().Err(); err != nil {
		return Value{}, false, err
	}
	if it.workingSet != nil {
		if err := it.workingSet.Release(); err != nil {
			cleanupErr := fmt.Errorf("%w: Table.SelectColumns working set cleanup retry: %w", ErrTableWorkingSetCleanup, err)
			it.workingSetReleaseErr = appendTableIteratorCloseError(it.workingSetReleaseErr, cleanupErr)
			return Value{}, false, cleanupErr
		}
		it.workingSet = nil
		it.workingSetReleaseErr = nil
	}

	if context == nil {
		context = NewEvaluationContext()
	}
	if stats := it.stats; stats != nil {
		nodeIDs := it.nodeIDs
		started := time.Now()
		defer func() {
			elapsed := time.Since(started)
			stats.addOperatorElapsedAtNode("Project", nodeIDs["Project"], elapsed)
			stats.addOperatorElapsedAtNode("Filter", nodeIDs["Filter"], elapsed)
		}()
	}
	for {
		if !it.hasPendingRow {
			row, ok, err := invokeTableIteratorNextOwned(it.inner, context)
			if err != nil {
				var cleanupOnlyErr joinCleanupOnlyError
				if errors.As(err, &cleanupOnlyErr) || isTransientEvaluationError(err) {
					return Value{}, false, err
				}
				return Value{}, false, it.fail(err)
			}
			if !ok {
				return Value{}, false, it.Close()
			}
			it.pendingRow = row
			it.hasPendingRow = true
			_, it.pendingSourceRowOwned = it.inner.(ownedTableIterator)
			it.hasPendingProjected = false
			it.predicateCursor = 0
			if it.stats != nil {
				it.addOperator("Project", TableOperatorStats{RowsIn: 1})
				it.addOperator("Filter", TableOperatorStats{RowsIn: 1})
			}
		}
		// Do not force projected fields or invoke predicates after source-side cancellation.
		if err := context.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
		row := it.pendingRow
		if !it.hasPendingProjected {
			workingSet := newTableWorkingSet(context)
			it.workingSet = workingSet
			projectionErr := func() error {
				if err := workingSet.Reserve(64); err != nil {
					return fmt.Errorf("Table.SelectColumns working set: %w", err)
				}
				projected, err := projectLazyRecord(row, it.names, it.names, it.optionalFields)
				if err != nil {
					return err
				}
				it.pendingProjected = projected
				it.hasPendingProjected = true
				return nil
			}()
			if projectionErr == nil {
				if err := workingSet.Release(); err != nil {
					cleanupErr := fmt.Errorf("%w: Table.SelectColumns working set cleanup: %w", ErrTableWorkingSetCleanup, err)
					it.workingSetReleaseErr = appendTableIteratorCloseError(it.workingSetReleaseErr, cleanupErr)
					return Value{}, false, cleanupErr
				}
				it.workingSet = nil
			}
			if projectionErr != nil {
				if isTransientEvaluationError(projectionErr) {
					return Value{}, false, projectionErr
				}
				return Value{}, false, it.fail(projectionErr)
			}
			if it.stats != nil {
				it.addOperator("Project", TableOperatorStats{RowsOut: 1})
			}
		}
		projected := it.pendingProjected
		keep := true
		if it.hasPendingKeep {
			keep = it.pendingKeep
		}
		for i := it.predicateCursor; !it.hasPendingKeep && i < len(it.predicates); i++ {
			restoreCompletion := context.deferPostCancellationForCallback()
			result, entered, invokeErr := invokeTableIteratorCallbackWithEntryOwned(it.predicates[i], projected, context, "Table.SelectRows projected predicate", &it.callbackArgumentReservations)
			if entered && it.stats != nil {
				it.addOperator("Filter", TableOperatorStats{PredicateEvaluations: 1})
			}
			if invokeErr != nil {
				restoreCompletion()
				wrapped := fmt.Errorf("Table.SelectRows row %d: %w", it.indexes[i], invokeErr)
				if isTransientEvaluationError(invokeErr) {
					return Value{}, false, wrapped
				}
				return Value{}, false, it.fail(wrapped)
			}
			value, valid := result.Logical()
			if !valid {
				restoreCompletion()
				return Value{}, false, it.fail(fmt.Errorf("Table.SelectRows row %d: %w: predicate must return logical", it.indexes[i], ErrTypeMismatch))
			}
			it.indexes[i]++
			it.predicateCursor = i + 1
			if !value {
				keep = false
				it.pendingKeep = false
				it.hasPendingKeep = true
			} else if i+1 == len(it.predicates) {
				it.pendingKeep = true
				it.hasPendingKeep = true
			}
			restoreCompletion()
			if err := context.HostContext().Err(); err != nil {
				return Value{}, false, err
			}
			if it.hasPendingKeep {
				break
			}
		}
		if !it.hasPendingKeep {
			it.pendingKeep = keep
			it.hasPendingKeep = true
		}
		if err := context.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
		keep = it.pendingKeep
		// The predicate decision is committed; callback tuples are temporary
		// working state and must not remain charged until iterator Close.
		// Keep the pending row/decision intact if a refund needs retry.
		if err := releaseTableIteratorCallbackReservations(&it.callbackArgumentReservations); err != nil {
			return Value{}, false, fmt.Errorf("Table.SelectRows callback argument release: %w", err)
		}
		// Projection and predicates have finished consuming the source row.
		// Refund its owned reservation before dropping the retryable decision;
		// if refund fails, keep the row and decision intact for the next call.
		if it.pendingSourceRowOwned {
			if keep && ownSource {
				it.publishedRowOwned = true
			} else {
				if err := releaseOwnedTableIteratorRow(it.inner); err != nil {
					return Value{}, false, fmt.Errorf("Table.SelectRows projected source row release: %w", err)
				}
				it.pendingSourceRowOwned = false
			}
		}
		it.pendingRow = Value{}
		it.hasPendingRow = false
		it.pendingKeep = false
		it.hasPendingKeep = false
		it.pendingProjected = Value{}
		it.hasPendingProjected = false
		it.pendingProjectionFields = nil
		it.projectionCursor = 0
		it.predicateCursor = 0
		if keep {
			if it.stats != nil {
				it.addOperator("Filter", TableOperatorStats{RowsOut: 1})
			}
			return projected, true, nil
		}
		if it.stats != nil {
			it.addOperator("Filter", TableOperatorStats{RowsRejected: 1})
		}
	}
}

func (it *projectFilterTableIterator) fail(err error) error {
	it.terminalErr = err
	return it.Close()
}

func (it *projectFilterTableIterator) releasePublishedRowReservation() error {
	if !it.publishedRowOwned {
		return nil
	}
	if err := releaseOwnedTableIteratorRow(it.inner); err != nil {
		return err
	}
	it.publishedRowOwned = false
	it.pendingSourceRowOwned = false
	return nil
}

func (it *projectFilterTableIterator) tableIteratorCleanupPending() bool {
	childPending, childStateErr := tableIteratorCleanupPendingSafely(it.inner)
	return childPending || childStateErr != nil || it.workingSet != nil || it.pendingSourceRowOwned || it.publishedRowOwned || len(it.callbackArgumentReservations) > 0
}

func (it *projectFilterTableIterator) Close() error {
	if !it.closed {
		it.closed = true
		it.pendingRow = Value{}
		it.hasPendingRow = false
		it.pendingProjected = Value{}
		it.hasPendingProjected = false
		it.pendingProjectionFields = nil
		it.projectionCursor = 0
		it.predicateCursor = 0
		it.pendingKeep = false
		it.hasPendingKeep = false
		it.names = nil
		it.predicates = nil
		it.indexes = nil
		it.stats = nil
		it.nodeIDs = nil

	}
	if it.workingSet != nil {
		if err := it.workingSet.Release(); err != nil {
			it.workingSetReleaseErr = appendTableIteratorCloseError(it.workingSetReleaseErr, fmt.Errorf("%w: Table.SelectColumns working set close cleanup: %w", ErrTableWorkingSetCleanup, err))
		} else {
			it.workingSet = nil
			// A successful refund resolves the local cleanup obligation. Do not
			// keep replaying an attempt-local error after the reservation is gone.
			it.workingSetReleaseErr = nil
		}
	}
	it.pendingChildErr = closeTableIteratorOnceAttemptWithNestedStats(&it.inner, &it.closeErr)
	callbackErr := releaseTableIteratorCallbackReservations(&it.callbackArgumentReservations)
	if it.inner == nil {
		it.pendingSourceRowOwned = false
		it.publishedRowOwned = false
	}
	aggregate := aggregateTableIteratorClosedResult(it.terminalErr, it.closeErr, errors.Join(it.pendingChildErr, callbackErr), it.workingSetReleaseErr)
	return cacheTableIteratorResult(&it.closedResultErr, aggregate)
}

// filterProjectTableIterator fuses source-row filtering followed by projection.
// Predicates see the complete input row; only surviving rows are projected.

type filterProjectTableIterator struct {
	inner          TableRowIterator
	optionalFields []bool
	// semanticLocalGroup snapshots the source owner before finish closes and
	// detaches the deferred child after a terminal source failure.
	semanticLocalGroup *localGroupStreamingIterator
	// semanticCompletedCloseErr snapshots the semantic owner's completed
	// source-Close history before Close detaches its transparent child chain.
	semanticCompletedCloseErr    error
	predicates                   []Value
	indexes                      []int
	names                        []string
	outputNames                  []string
	stats                        *TableExecutionStats
	nodeIDs                      map[string]string
	callbackArgumentReservations []*retainedByteReservation

	// Retain the source row across transient predicate/projection failures.
	// The source cursor has already advanced when Next returns such an error.
	pendingRow              Value
	hasPendingRow           bool
	pendingSourceRowOwned   bool
	publishedRowOwned       bool
	pendingProjectionFields []RecordField
	projectionCursor        int
	predicateCursor         int
	pendingKeep             bool
	hasPendingKeep          bool
	closeErr                error
	terminalErr             error
	pendingChildErr         error
	closedResultErr         error
	closed                  bool
	workingSet              *tableWorkingSet
	workingSetReleaseErr    error
}

func (it *filterProjectTableIterator) tableIteratorPreservesSparseOptionalFields() bool {
	return tableIteratorPreservesSparseOptionalFields(it.inner)
}

func (it *filterProjectTableIterator) addOperator(name string, delta TableOperatorStats) {
	if it.stats != nil {
		it.stats.addOperatorAtNode(name, it.nodeIDs[name], delta)
	}
}

func (it *filterProjectTableIterator) addElapsed(name string, elapsed time.Duration) {
	if it.stats != nil {
		it.stats.addOperatorElapsedAtNode(name, it.nodeIDs[name], elapsed)
	}
}

func (it *filterProjectTableIterator) tableIteratorHasPendingOutput() bool {
	if it == nil || it.closed || it.inner == nil {
		return false
	}
	return tableIteratorHasPendingOutput(it.inner)
}

func (it *filterProjectTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	return it.next(context, false)
}

func (it *filterProjectTableIterator) nextOwned(context *EvaluationContext) (Value, bool, error) {
	return it.next(context, true)
}

func (it *filterProjectTableIterator) next(context *EvaluationContext, ownSource bool) (Value, bool, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	// Pending/closed diagnostics take precedence over caller cancellation.
	if it.closed {
		err, _ := tableIteratorClosedNextResult(context, true, it.terminalErr, it.closeErr, it.pendingChildErr, it.workingSetReleaseErr, &it.closedResultErr)
		return Value{}, false, err
	}
	if err := transferTableIteratorCallbackReservations(it.callbackArgumentReservations, context); err != nil {
		return Value{}, false, err
	}
	if err := context.HostContext().Err(); err != nil {
		return Value{}, false, err
	}
	if it.workingSet != nil {
		if err := it.workingSet.Release(); err != nil {
			cleanupErr := fmt.Errorf("%w: Table.SelectColumns working set cleanup retry: %w", ErrTableWorkingSetCleanup, err)
			it.workingSetReleaseErr = appendTableIteratorCloseError(it.workingSetReleaseErr, cleanupErr)
			return Value{}, false, cleanupErr
		}
		it.workingSet = nil
		it.workingSetReleaseErr = nil
	}

	if context == nil {
		context = NewEvaluationContext()
	}
	if stats := it.stats; stats != nil {
		nodeIDs := it.nodeIDs
		started := time.Now()
		defer func() {
			elapsed := time.Since(started)
			stats.addOperatorElapsedAtNode("Filter", nodeIDs["Filter"], elapsed)
			stats.addOperatorElapsedAtNode("Project", nodeIDs["Project"], elapsed)
		}()
	}
	for {
		if !it.hasPendingRow {
			row, ok, err := invokeTableIteratorNextOwned(it.inner, context)
			if err != nil {
				var cleanupOnlyErr joinCleanupOnlyError
				if errors.As(err, &cleanupOnlyErr) || isTransientEvaluationError(err) {
					return Value{}, false, err
				}
				return Value{}, false, it.finish(err)
			}
			if !ok {
				return Value{}, false, it.Close()
			}
			it.pendingRow = row
			it.hasPendingRow = true
			_, it.pendingSourceRowOwned = it.inner.(ownedTableIterator)
			it.predicateCursor = 0
			if it.stats != nil {
				it.addOperator("Filter", TableOperatorStats{RowsIn: 1})
			}
		}

		// Source acquisition can itself cancel the consumer; keep the row for retry.
		if err := context.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
		row := it.pendingRow
		keep := true
		if it.hasPendingKeep {
			keep = it.pendingKeep
		}
		for i := it.predicateCursor; !it.hasPendingKeep && i < len(it.predicates); i++ {
			restoreCompletion := context.deferPostCancellationForCallback()
			result, entered, invokeErr := invokeTableIteratorCallbackWithEntryOwned(it.predicates[i], row, context, "Table.SelectRows predicate", &it.callbackArgumentReservations)
			if entered && it.stats != nil {
				it.addOperator("Filter", TableOperatorStats{PredicateEvaluations: 1})
			}
			if invokeErr != nil {
				restoreCompletion()
				wrapped := fmt.Errorf("Table.SelectRows row %d: %w", it.indexes[i], invokeErr)
				if isTransientEvaluationError(invokeErr) {
					return Value{}, false, wrapped
				}
				return Value{}, false, it.finish(wrapped)
			}
			value, valid := result.Logical()
			if !valid {
				restoreCompletion()
				return Value{}, false, it.finish(fmt.Errorf("Table.SelectRows row %d: %w: predicate must return logical", it.indexes[i], ErrTypeMismatch))
			}
			it.indexes[i]++
			it.predicateCursor = i + 1
			if !value {
				keep = false
				it.pendingKeep = false
				it.hasPendingKeep = true
			} else if i+1 == len(it.predicates) {
				it.pendingKeep = true
				it.hasPendingKeep = true
			}
			restoreCompletion()
			if err := context.HostContext().Err(); err != nil {
				return Value{}, false, err
			}
			if it.hasPendingKeep {
				break
			}
		}
		if !it.hasPendingKeep {
			it.pendingKeep = keep
			it.hasPendingKeep = true
		}
		if err := context.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
		keep = it.pendingKeep
		if !keep {
			// A rejected row has no projection phase; once its predicate decision
			// is committed, its callback tuple is no longer needed.
			if err := releaseTableIteratorCallbackReservations(&it.callbackArgumentReservations); err != nil {
				return Value{}, false, fmt.Errorf("Table.SelectRows callback argument release: %w", err)
			}
			if it.stats != nil {
				it.addOperator("Filter", TableOperatorStats{RowsRejected: 1})
			}
			if it.pendingSourceRowOwned {
				if err := releaseOwnedTableIteratorRow(it.inner); err != nil {
					return Value{}, false, fmt.Errorf("Table.SelectRows source row release: %w", err)
				}
				it.pendingSourceRowOwned = false
			}
			it.pendingRow = Value{}
			it.hasPendingRow = false
			it.pendingProjectionFields = nil
			it.projectionCursor = 0
			it.predicateCursor = 0
			it.pendingKeep = false
			it.hasPendingKeep = false
			continue
		}

		var projected Value
		workingSet := newTableWorkingSet(context)
		it.workingSet = workingSet
		projectionErr := func() error {
			if err := workingSet.Reserve(64); err != nil {
				return fmt.Errorf("Table.SelectColumns working set: %w", err)
			}
			var err error
			outputNames := it.outputNames
			if outputNames == nil {
				outputNames = it.names
			}
			projected, err = projectLazyRecord(row, it.names, outputNames, it.optionalFields)
			return err
		}()
		if releaseErr := workingSet.Release(); releaseErr != nil {
			cleanupErr := fmt.Errorf("%w: Table.SelectColumns working set cleanup: %w", ErrTableWorkingSetCleanup, releaseErr)
			it.workingSetReleaseErr = appendTableIteratorCloseError(it.workingSetReleaseErr, cleanupErr)
			return Value{}, false, joinTableIteratorCloseErrors(projectionErr, cleanupErr)
		}
		it.workingSet = nil
		if projectionErr != nil {
			if isTransientEvaluationError(projectionErr) {
				return Value{}, false, projectionErr
			}
			return Value{}, false, it.finish(projectionErr)
		}
		// Keep the callback tuple charged while projection is pending so a
		// transient working-set failure can resume without under-accounting.
		// Once projection succeeds, both predicate and projection have consumed
		// the tuple and its temporary reservation can be refunded.
		if err := releaseTableIteratorCallbackReservations(&it.callbackArgumentReservations); err != nil {
			return Value{}, false, fmt.Errorf("Table.SelectRows callback argument release: %w", err)
		}
		if it.pendingSourceRowOwned {
			if ownSource {
				it.publishedRowOwned = true
			} else {
				if err := releaseOwnedTableIteratorRow(it.inner); err != nil {
					return Value{}, false, fmt.Errorf("Table.SelectColumns source row release: %w", err)
				}
				it.pendingSourceRowOwned = false
			}
		}
		if it.stats != nil {
			it.addOperator("Filter", TableOperatorStats{RowsOut: 1})
			it.addOperator("Project", TableOperatorStats{RowsIn: 1})
			it.addOperator("Project", TableOperatorStats{RowsOut: 1})
		}
		it.pendingRow = Value{}
		it.hasPendingRow = false
		it.pendingProjectionFields = nil
		it.projectionCursor = 0
		it.predicateCursor = 0
		it.pendingKeep = false
		it.hasPendingKeep = false
		return projected, true, nil
	}
}

func (it *filterProjectTableIterator) finish(err error) error {
	it.semanticLocalGroup = tableIteratorLocalGroupFromTransparentChain(it.inner)
	if it.semanticLocalGroup == nil {
		it.semanticLocalGroup, _ = tableIteratorLocalGroupFromDeferredPipeline(it.inner)
	}
	// The semantic LocalGroup can close and detach its Join/probe subtree
	// during this same terminal Next unwind. Snapshot completed Close history
	// while the owner is still reachable so the outer validating boundary can
	// persist the independent probe Close error for explicit Close retries.
	if it.semanticLocalGroup != nil {
		// The LocalGroup may still classify a concrete source Close failure as
		// part of its live handoff while another owner remains pending. The
		// completed accessor intentionally excludes that retry boundary, but
		// the public terminal Next has already published the failure and the
		// semantic owner may detach before explicit Close can observe it.
		// Snapshot both diagnostic channels before detachment; the normalizer
		// deduplicates overlap between completed and pending snapshots.
		it.semanticCompletedCloseErr = joinTableIteratorCloseErrors(
			tableIteratorCompletedCloseDiagnostic(it.semanticLocalGroup),
			tableIteratorPendingCloseDiagnostic(it.semanticLocalGroup),
		)
	}
	it.terminalErr = tableIteratorStableTerminalError(it.inner)
	if it.terminalErr == nil {
		it.terminalErr = err
	}
	return it.Close()
}

func (it *filterProjectTableIterator) releasePublishedRowReservation() error {
	if !it.publishedRowOwned {
		return nil
	}
	if err := releaseOwnedTableIteratorRow(it.inner); err != nil {
		return err
	}
	it.publishedRowOwned = false
	it.pendingSourceRowOwned = false
	return nil
}

func (it *filterProjectTableIterator) tableIteratorCleanupPending() bool {
	childPending, childStateErr := tableIteratorCleanupPendingSafely(it.inner)
	return childPending || childStateErr != nil || it.workingSet != nil || it.pendingSourceRowOwned || it.publishedRowOwned || len(it.callbackArgumentReservations) > 0
}

func (it *filterProjectTableIterator) Close() error {
	if !it.closed {
		it.closed = true
		it.pendingRow = Value{}
		it.hasPendingRow = false
		it.pendingProjectionFields = nil
		it.projectionCursor = 0
		it.predicateCursor = 0
		it.pendingKeep = false
		it.hasPendingKeep = false
		it.predicates = nil
		it.indexes = nil
		it.names = nil
		it.outputNames = nil
		it.stats = nil
		it.nodeIDs = nil

	}
	if it.workingSet != nil {
		if err := it.workingSet.Release(); err != nil {
			it.workingSetReleaseErr = appendTableIteratorCloseError(it.workingSetReleaseErr, fmt.Errorf("%w: Table.SelectColumns working set close cleanup: %w", ErrTableWorkingSetCleanup, err))
		} else {
			it.workingSet = nil
			it.workingSetReleaseErr = nil
		}
	}
	it.pendingChildErr = closeTableIteratorOnceAttemptWithNestedStats(&it.inner, &it.closeErr)
	callbackErr := releaseTableIteratorCallbackReservations(&it.callbackArgumentReservations)
	if it.inner == nil {
		it.pendingSourceRowOwned = false
		it.publishedRowOwned = false
	}
	// Keep the semantic LocalGroup's pre-detach Close snapshot in the
	// public Close result. The snapshot may be the only remaining owner of a
	// concrete Probe Close failure after the fused child chain has detached.
	closeHistory := appendTableIteratorCloseError(it.closeErr, it.semanticCompletedCloseErr)
	aggregate := aggregateTableIteratorClosedResult(it.terminalErr, closeHistory, errors.Join(it.pendingChildErr, callbackErr), it.workingSetReleaseErr)
	return cacheTableIteratorResult(&it.closedResultErr, aggregate)
}

// transformTableIterator applies a lazy row transformation while retaining
// the current source row across retryable evaluation failures.

type transformTableIterator struct {
	inner                   TableRowIterator
	transform               func(Value, *EvaluationContext) (Value, error)
	transformWithWorkingSet func(Value, *EvaluationContext, *tableWorkingSet) (Value, error)
	index                   int
	label                   string
	stats                   *TableExecutionStats

	// The upstream cursor has already advanced when a row transformation
	// fails. Keep that row until the callback succeeds so transient context
	// failures can be retried with a fresh EvaluationContext without dropping
	// input. When the source supports owned-row publication, this iterator
	// retains and refunds that row reservation around the transform attempt.
	pendingRow           Value
	hasPendingRow        bool
	pendingResult        Value
	hasPendingResult     bool
	closeErr             error
	terminalErr          error
	pendingChildErr      error
	closedResultErr      error
	closed               bool
	workingSet           *tableWorkingSet
	workingSetReleaseErr error
	// skipRetainedOutputRowReservation marks transformations whose output is
	// an intermediate row consumed by a downstream adapter rather than a
	// separately retained public row.
	skipRetainedOutputRowReservation bool
	preserveSparseOptionalFields     bool
	pendingSourceRowOwned            bool
	pendingSourceRowReleaseErr       error
}

func (it *transformTableIterator) tableIteratorHasPendingOutput() bool {
	if it == nil || it.closed || it.inner == nil {
		return false
	}
	return tableIteratorHasPendingOutput(it.inner)
}

// tableIteratorRequiresRetainedOutputRowReservation reports whether this
// transform publishes a row that remains independently retained. Most
// transforms require the outer validator to account for their output; adapters
// that produce only an intermediate row can explicitly opt out.
func (it *transformTableIterator) tableIteratorRequiresRetainedOutputRowReservation() bool {
	return it != nil && !it.skipRetainedOutputRowReservation
}

func (it *transformTableIterator) tableIteratorPreservesSparseOptionalFields() bool {
	return it != nil && it.preserveSparseOptionalFields
}

func (it *transformTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	// Pending/closed diagnostics take precedence over caller cancellation.
	if it.closed {
		err, _ := tableIteratorClosedNextResult(context, true, it.terminalErr, it.closeErr, it.pendingChildErr, errors.Join(it.workingSetReleaseErr, it.pendingSourceRowReleaseErr), &it.closedResultErr)
		return Value{}, false, err
	}
	if err := it.releasePendingSourceRow(); err != nil {
		return Value{}, false, err
	}
	if err := context.HostContext().Err(); err != nil {
		return Value{}, false, err
	}
	if it.workingSet != nil {
		if err := it.workingSet.Release(); err != nil {
			cleanupErr := fmt.Errorf("%w: %s working set cleanup retry: %w", ErrTableWorkingSetCleanup, it.label, err)
			it.workingSetReleaseErr = appendTableIteratorCloseError(it.workingSetReleaseErr, cleanupErr)
			return Value{}, false, cleanupErr
		}
		it.workingSet = nil
		it.workingSetReleaseErr = nil
	}
	// If transformation completed and only its temporary reservation refund
	// failed, publish the retained result immediately after refund recovery.
	// Allocating another working set here could fail under a tight budget and
	// incorrectly turn a recoverable cleanup error into row loss.
	if it.hasPendingResult {
		result := it.pendingResult
		it.pendingResult = Value{}
		it.hasPendingResult = false
		it.pendingRow = Value{}
		it.hasPendingRow = false
		it.index++
		if it.stats != nil && it.label == "Table.SelectColumns" {
			it.stats.addOperator("Project", TableOperatorStats{RowsOut: 1})
		}
		return result, true, nil
	}

	if context == nil {
		context = NewEvaluationContext()
	}
	if stats := it.stats; stats != nil && it.label == "Table.SelectColumns" {
		started := time.Now()
		defer func() { stats.addOperatorElapsed("Project", time.Since(started)) }()
	}
	var row Value
	if it.hasPendingRow {
		row = it.pendingRow
	} else {
		var ok bool
		var err error
		row, ok, err = invokeTableIteratorNextOwned(it.inner, context)
		if err != nil {
			// A child can reach durable EOF while deferring its Next-triggered
			// Close to the next explicit cleanup boundary. Keep that marker
			// retryable here; finish() would incorrectly promote it to a
			// permanent terminal read error and poison every later Close.
			var cleanupOnlyErr joinCleanupOnlyError
			if errors.As(err, &cleanupOnlyErr) {
				return Value{}, false, err
			}
			if isTransientEvaluationError(err) {
				if cacheErr := releaseTableIteratorTransientCaches(it.inner); cacheErr != nil {
					return Value{}, false, errors.Join(err, cacheErr)
				}
				return Value{}, false, err
			}
			return Value{}, false, it.finish(err)
		}
		if !ok {
			return Value{}, false, it.Close()
		}
		it.pendingSourceRowOwned = true
		it.pendingRow = row
		it.hasPendingRow = true
		if it.stats != nil && it.label == "Table.SelectColumns" {
			it.stats.addOperator("Project", TableOperatorStats{RowsIn: 1})
		}
	}
	// The pending row is retained if the source canceled this consumer while
	// returning it; avoid running a transform callback in that canceled turn.
	if err := context.HostContext().Err(); err != nil {
		if releaseErr := it.releasePendingSourceRow(); releaseErr != nil {
			return Value{}, false, errors.Join(err, releaseErr)
		}
		return Value{}, false, err
	}
	workingSet := newTableWorkingSet(context)
	it.workingSet = workingSet
	if err := workingSet.Reserve(64); err != nil {
		wrapped := fmt.Errorf("%s row %d working set: %w", it.label, it.index, err)
		if releaseErr := it.releasePendingSourceRow(); releaseErr != nil {
			wrapped = errors.Join(wrapped, releaseErr)
		}
		if isTransientEvaluationError(err) {
			if cacheErr := releaseTableIteratorTransientCaches(it.inner); cacheErr != nil {
				wrapped = errors.Join(wrapped, cacheErr)
			}
		}
		return Value{}, false, it.fail(wrapped)
	}
	if !it.hasPendingResult {
		var result Value
		var transformErr error
		if it.transformWithWorkingSet != nil {
			result, transformErr = it.transformWithWorkingSet(row, context, workingSet)
		} else {
			result, transformErr = it.transform(row, context)
		}
		if transformErr != nil {
			wrapped := fmt.Errorf("%s row %d: %w", it.label, it.index, transformErr)
			if releaseErr := it.releasePendingSourceRow(); releaseErr != nil {
				return Value{}, false, errors.Join(wrapped, releaseErr)
			}
			if releaseErr := workingSet.Release(); releaseErr != nil {
				cleanupErr := fmt.Errorf("%w: %s working set cleanup: %w", ErrTableWorkingSetCleanup, it.label, releaseErr)
				it.workingSetReleaseErr = appendTableIteratorCloseError(it.workingSetReleaseErr, cleanupErr)
				wrapped = joinTableIteratorCloseErrors(wrapped, cleanupErr)
			} else {
				it.workingSet = nil
				it.workingSetReleaseErr = nil
			}
			if isTransientEvaluationError(transformErr) {
				if cacheErr := releaseTableIteratorTransientCaches(it.inner); cacheErr != nil {
					return Value{}, false, errors.Join(wrapped, cacheErr)
				}
				return Value{}, false, wrapped
			}
			return Value{}, false, it.finish(wrapped)
		}
		it.pendingResult = result
		it.hasPendingResult = true
		if releaseErr := it.releasePendingSourceRow(); releaseErr != nil {
			return Value{}, false, releaseErr
		}
	}
	if err := context.HostContext().Err(); err != nil {
		return Value{}, false, err
	}
	if releaseErr := workingSet.Release(); releaseErr != nil {
		cleanupErr := fmt.Errorf("%w: %s working set cleanup: %w", ErrTableWorkingSetCleanup, it.label, releaseErr)
		it.workingSetReleaseErr = appendTableIteratorCloseError(it.workingSetReleaseErr, cleanupErr)
		return Value{}, false, cleanupErr
	}
	it.workingSet = nil
	result := it.pendingResult
	it.pendingResult = Value{}
	it.hasPendingResult = false
	it.pendingRow = Value{}
	it.hasPendingRow = false
	it.index++
	if it.stats != nil && it.label == "Table.SelectColumns" {
		it.stats.addOperator("Project", TableOperatorStats{RowsOut: 1})
	}
	return result, true, nil
}

func (it *transformTableIterator) releasePendingSourceRow() error {
	if it == nil || !it.pendingSourceRowOwned {
		return nil
	}
	if err := releaseOwnedTableIteratorRow(it.inner); err != nil {
		it.pendingSourceRowReleaseErr = fmt.Errorf("%s source row reservation release: %w", it.label, err)
		return it.pendingSourceRowReleaseErr
	}
	// The transformed output is now independent of its source checkpoint.
	// Drop any remaining transient schema/index caches in the source subtree
	// as well as the owned row token; otherwise nested validators can retain
	// their indexes in the first caller context after the output is staged.
	if err := releaseTableIteratorTransientCaches(it.inner); err != nil {
		it.pendingSourceRowReleaseErr = fmt.Errorf("%s source transient cache release: %w", it.label, err)
		return it.pendingSourceRowReleaseErr
	}
	it.pendingSourceRowOwned = false
	it.pendingSourceRowReleaseErr = nil
	return nil
}

func (it *transformTableIterator) releasePublishedRowReservation() error {
	if it == nil {
		return nil
	}
	return it.releasePendingSourceRow()
}

func (it *transformTableIterator) releaseTransientCaches() error {
	if it == nil {
		return nil
	}
	return releaseTableIteratorTransientCaches(it.inner)
}

func (it *transformTableIterator) fail(err error) error {
	if isTransientEvaluationError(err) {
		return err
	}
	return it.finish(err)
}

func (it *transformTableIterator) finish(err error) error {
	// Preserve the child's stable read cause separately from any joined
	// terminal Next+Close result before Close detaches the child.
	it.terminalErr = tableIteratorStableTerminalError(it.inner)
	if it.terminalErr == nil {
		it.terminalErr = err
	}
	return it.Close()
}

func (it *transformTableIterator) tableIteratorCleanupPending() bool {
	childPending, childStateErr := tableIteratorCleanupPendingSafely(it.inner)
	return childPending || childStateErr != nil || it.workingSet != nil || it.pendingSourceRowOwned
}

func (it *transformTableIterator) Close() error {
	// Once all cleanup owners are detached, replay the exact first Close
	// result. If an owner remains, a new explicit Close is a fresh cleanup
	// attempt and may replace the prior attempt-local diagnostic.
	if it.closed && it.closedResultErr != nil && it.inner == nil &&
		it.workingSet == nil && !it.pendingSourceRowOwned &&
		it.pendingSourceRowReleaseErr == nil {
		return it.closedResultErr
	}
	it.closedResultErr = nil
	// A previous source-row/cache release may have failed before the child
	// Close completed that cleanup. Once the child is detached and no owned
	// source row remains, discard that attempt-local diagnostic on retry.
	if !it.pendingSourceRowOwned && it.inner == nil {
		it.pendingSourceRowReleaseErr = nil
	}
	if !it.closed {
		it.closed = true
		it.pendingRow = Value{}
		it.hasPendingRow = false
		it.pendingResult = Value{}
		it.hasPendingResult = false
		// Transform closures can capture the full evaluation environment.
		it.transform = nil
		it.transformWithWorkingSet = nil
		it.stats = nil

	}
	if it.workingSet != nil {
		if err := it.workingSet.Release(); err != nil {
			it.workingSetReleaseErr = appendTableIteratorCloseError(
				it.workingSetReleaseErr,
				fmt.Errorf("%w: %s working set close cleanup: %w", ErrTableWorkingSetCleanup, it.label, err),
			)
		} else {
			it.workingSet = nil
			it.workingSetReleaseErr = nil
		}
	}
	if releaseErr := it.releasePendingSourceRow(); releaseErr != nil {
		it.pendingSourceRowReleaseErr = releaseErr
	}
	it.pendingChildErr = closeTableIteratorOnceAttemptWithNestedStats(&it.inner, &it.closeErr)
	// Once the child has been detached, its Close completed the source
	// subtree cleanup even if an earlier row/cache release attempt produced
	// an independent diagnostic. Do not keep the source-row ownership bit
	// armed after that ownership chain is gone; the diagnostic remains
	// available to this Close caller and is cleared on the next explicit retry.
	if it.inner == nil {
		it.pendingSourceRowOwned = false
	}
	aggregate := aggregateTableIteratorClosedResult(it.terminalErr, it.closeErr, errors.Join(it.pendingChildErr, it.pendingSourceRowReleaseErr), it.workingSetReleaseErr)
	return cacheTableIteratorResult(&it.closedResultErr, aggregate)
}

func NewLazyTable(columns []TableColumn, factory TableIteratorFactory) (*Table, error) {
	if factory == nil {
		return nil, fmt.Errorf("table iterator factory must not be nil")
	}
	if _, err := NewTable(columns, nil); err != nil {
		return nil, err
	}
	return &Table{columns: cloneTableColumns(columns), iteratorFactory: factory}, nil
}

// Iterate opens an independent, schema-validating row iterator.

func (t *Table) Iterate() (TableRowIterator, error) {
	if t == nil {
		return nil, fmt.Errorf("nil table")
	}
	var inner TableRowIterator
	if t.iteratorFactory == nil {
		inner = &sliceTableIterator{rows: t.rows}
	} else {
		var err error
		inner, err = invokeTableIteratorFactory(t.iteratorFactory)
		if err != nil {
			// A factory may have acquired resources before discovering an
			// initialization error. If it returns a partial iterator, release
			// it here and preserve both failures for the caller.
			if inner != nil {
				if closeErr := invokeTableIteratorClose(inner); closeErr != nil {
					return nil, joinTableIteratorCloseErrors(err, fmt.Errorf("close partially initialized table iterator: %w", closeErr))
				}
			}
			return nil, err
		}
		if inner == nil {
			return nil, fmt.Errorf("table iterator factory returned nil")
		}
	}
	// Materialized rows have already crossed a validating constructor
	// boundary. Some lazy sources also publish fully normalized immutable
	// records themselves. Keep the common validating wrapper for row-budget
	// accounting, but do not rebuild records those sources have already
	// validated and normalized.
	_, rowsAlreadyNormalized := inner.(interface{ tableRowsAlreadyNormalized() })
	return &validatingTableIterator{
		inner:         inner,
		columns:       t.columns,
		normalizeRows: t.iteratorFactory != nil && !rowsAlreadyNormalized,
	}, nil
}

// Materialize consumes the table into a finite snapshot. maxRows <= 0 means
// no additional local cap; the shared EvaluationContext row budget always applies.

func (t *Table) Materialize(context *EvaluationContext, maxRows int) (*Table, error) {
	result, reservation, err := t.materializeWithReservation(context, maxRows)
	if err == nil && result != nil && reservation != nil {
		result.preserveSparseOptionalRows = t.preserveSparseOptionalRows
		if !t.preserveSparseOptionalRows {
			// Sparse optional rows are an intermediate representation only. The
			// public Materialize boundary publishes ordinary records, where an
			// omitted optional field is represented by a null placeholder.
			indexes := make(map[string]int, len(result.columns))
			for index, column := range result.columns {
				indexes[column.Name] = index
			}
			for rowIndex, row := range result.rows {
				normalized, normalizeErr := normalizeTableRowForFinalConsumer(
					result.columns, indexes, row, rowIndex, context, reservation,
				)
				if normalizeErr != nil {
					err = fmt.Errorf("Table.Materialize row %d final normalization: %w", rowIndex, normalizeErr)
					break
				}
				result.rows[rowIndex] = normalized
			}
		}
	}
	if reservation != nil {
		if err == nil {
			// Materialize returns the snapshot without exposing its reservation
			// token. Transfer responsibility to the enclosing evaluation result:
			// keep the budget charge, but do not leave an unreachable owner token.
			reservation.Detach()
		} else {
			// The internal materializer already attempted rollback. Retry once;
			// if that also fails, return an error that continues to own the token.
			if cleanupErr := reservation.Release(); cleanupErr != nil {
				err = errors.Join(err, fmt.Errorf("Table.Materialize rollback: %w", cleanupErr))
				err = retainTableReservationCleanup("Table.Materialize rollback", err, reservation)
			}
		}
	}
	if err != nil {
		// Failed materialization must never publish a partially built snapshot,
		// even if the internal rollback returned one alongside its error.
		result = nil
	}
	return result, err
}

// materializeWithReservation returns a snapshot together with the exact
// retained-byte reservation for its detached schema and row-slot storage.
// The caller owns the reservation and must release it when the snapshot is
// discarded. Failed materialization rolls back only bytes charged by this call.

func (t *Table) materializeWithReservation(context *EvaluationContext, maxRows int) (result *Table, reservation *retainedByteReservation, err error) {
	result, reservation, _, err = t.materializeWithReservationAndStats(context, maxRows, false)
	if err != nil {
		// The deferred rollback may itself have failed and left a live token in
		// the named result. The snapshot is never valid on an error path.
		result = nil
	}
	return result, reservation, err
}

// materializeWithReservationAndStats optionally instruments the same traversal
// that materializes rows, avoiding a second pass solely for diagnostics.

func (t *Table) materializeWithReservationAndStats(context *EvaluationContext, maxRows int, withStats bool) (result *Table, reservation *retainedByteReservation, statsSnapshot TableExecutionStatsSnapshot, resultErr error) {
	if t == nil {
		return nil, nil, statsSnapshot, fmt.Errorf("nil table")
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	var iterator TableRowIterator
	var stats *TableExecutionStats
	var err error
	if withStats {
		iterator, stats, err = t.IterateWithStats()
	} else {
		iterator, err = t.Iterate()
	}
	if err != nil {
		return nil, nil, statsSnapshot, err
	}
	reservation = newRetainedByteReservation(context)
	defer func() {
		if closeErr := invokeTableIteratorClose(iterator); closeErr != nil && !errors.Is(resultErr, closeErr) {
			resultErr = joinTableIteratorCloseErrors(resultErr, fmt.Errorf("table iterator close: %w", closeErr))
		}
		if stats != nil {
			statsSnapshot = stats.Snapshot()
		}
		if resultErr == nil {
			// Success publishes both the snapshot and its live reservation token.
			return
		}
		// Failed publication must never surface a partially built snapshot.
		result = nil
		if releaseErr := reservation.Release(); releaseErr != nil {
			// Keep the live token in the named return value so internal callers
			// can repair the accounting and retry the refund. Never silently
			// discard ownership when Release reports failure.
			resultErr = joinTableIteratorCloseErrors(resultErr, fmt.Errorf("table materialization reservation release: %w", releaseErr))
			return
		}
		reservation = nil
	}()
	if err := reserveTableColumnsSchema(reservation, t.columns, "Table.Materialize schema"); err != nil {
		return nil, reservation, statsSnapshot, err
	}
	columns := cloneTableColumns(t.columns)
	rows := make([]Value, 0)
	for {
		if err := context.HostContext().Err(); err != nil {
			return nil, reservation, statsSnapshot, err
		}
		if maxRows > 0 && len(rows) >= maxRows {
			return nil, reservation, statsSnapshot, ErrTableMaterializationLimit
		}
		row, ok, err := invokeTableIteratorNextOwned(iterator, context)
		if err != nil {
			// EOF remains authoritative when a nested validator reports only
			// that its Next-triggered child cleanup was deferred. Materialize
			// owns the cursor and can advance that cleanup boundary immediately;
			// do not fail a completed snapshot for a retryable EOF-only marker.
			if isOnlyTableIteratorCleanupHandoffError(err) {
				// A cleanup-only diagnostic can be reported after the probe side
				// has reached EOF while a Join still owns committed right-tail
				// rows. Those rows remain part of the materialized result: advance
				// the iterator again instead of closing the Join and discarding
				// its build snapshot.
				if tail, ok := iterator.(interface{ tableIteratorHasPendingOutput() bool }); ok && tail.tableIteratorHasPendingOutput() {
					continue
				}
				if cleanupErr := retryTableIteratorEOFCleanup(iterator, nil); cleanupErr != nil {
					return nil, reservation, statsSnapshot, errors.Join(err, cleanupErr)
				}
				break
			}
			return nil, reservation, statsSnapshot, err
		}
		if !ok {
			// Some adapters complete their EOF transition before the root
			// validator observes it. Drain cleanup here as well as in the
			// cleanup-only Next-error path; the deferred Close below is only a
			// final safety net, not the retry protocol.
			if cleanupErr := retryTableIteratorEOFCleanup(iterator, nil); cleanupErr != nil {
				return nil, reservation, statsSnapshot, cleanupErr
			}
			break
		}
		if err := reservation.Reserve(24); err != nil {
			return nil, reservation, statsSnapshot, fmt.Errorf("Table.Materialize row %d result slot: %w", len(rows), err)
		}
		rows = append(rows, row)
		// Materialization now owns an independent snapshot slot for this row.
		// Release the source iterator's published-row reservation immediately;
		// ordinary Next would detach that charge into the evaluation context,
		// leaving an unowned retained-byte balance after the source is closed.
		if err := releaseOwnedTableIteratorRow(iterator); err != nil {
			return nil, reservation, statsSnapshot, fmt.Errorf("Table.Materialize row %d source reservation release: %w", len(rows)-1, err)
		}
	}
	materialized := &Table{
		columns:      columns,
		versionState: t.ensureVersionState(),
		changeSet:    cloneTableChangeSet(t.changeSet),
		rows:         rows,
	}
	// Materialization changes the storage strategy, not the semantic origin
	// of the columns. Preserve the source's explain plan as detached metadata:
	// retaining the source Table here would also retain its rows and callbacks.
	materialized.columnLineage = cloneColumnLineage(t.columnLineage)
	materialized.planOperation = "Materialize"
	materialized.planDetails = fmt.Sprintf("rows=%d", len(rows))
	materialized.planSourceNodes = []TablePlanNode{t.Plan()}
	return materialized, reservation, statsSnapshot, nil
}

// Buffer eagerly materializes a table into an independent snapshot.
// The returned table no longer depends on the source iterator or its producer.

func (t *Table) Buffer(context *EvaluationContext) (*Table, error) {
	return t.Materialize(context, 0)
}

// CountRows counts a finite table by consuming its iterator and charging every row
// to the same evaluation-wide budget used by materialization and nested operators.

func (t *Table) CountRows(context *EvaluationContext) (count int64, resultErr error) {
	if t == nil {
		return 0, fmt.Errorf("nil table")
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	iterator, err := t.Iterate()
	if err != nil {
		return 0, err
	}
	defer func() {
		if closeErr := invokeTableIteratorClose(iterator); closeErr != nil && !errors.Is(resultErr, closeErr) {
			resultErr = joinTableIteratorCloseErrors(resultErr, fmt.Errorf("table iterator close: %w", closeErr))
		}
	}()
	for {
		if err := context.HostContext().Err(); err != nil {
			return 0, err
		}
		_, ok, err := invokeTableIteratorNextOwned(iterator, context)
		if err != nil {
			// EOF cleanup diagnostics are retryable ownership signals, not
			// row-read failures. Match Materialize's EOF handling, including
			// committed output tails that must be drained before closing.
			if isOnlyTableIteratorCleanupHandoffError(err) {
				if tail, ok := iterator.(interface{ tableIteratorHasPendingOutput() bool }); ok && tail.tableIteratorHasPendingOutput() {
					continue
				}
				if cleanupErr := retryTableIteratorEOFCleanup(iterator, err); cleanupErr != nil {
					return 0, cleanupErr
				}
				return count, nil
			}
			return 0, err
		}
		if !ok {
			return count, nil
		}
		count++
		// CountRows is a terminal consumer, not the recipient of a public row.
		// Keep the row's retained-byte reservation owned until the count has
		// committed, then refund it rather than detaching it into the context.
		if releaseErr := releaseOwnedTableIteratorRow(iterator); releaseErr != nil {
			return 0, fmt.Errorf("Table.CountRows row %d source reservation release: %w", count-1, releaseErr)
		}
	}
}

// rowAt returns the record for a zero-based table position. M item access over
// a table selects a row, so `t{0}` is the row record at position zero. Eager
// materialized tables index their retained rows directly; operator-backed and
// lazy tables consume a fresh iterator up to the requested position, because
// positional access must not force the complete table.

func (t *Table) rowAt(context *EvaluationContext, index int64) (result Value, resultErr error) {
	if t == nil {
		return Value{}, ErrTypeMismatch
	}
	if index < 0 {
		return Value{}, ErrListIndexOutOfRange
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	materialized := t.iteratorFactory == nil && t.distinctSource == nil && t.filterSource == nil &&
		t.projectionSource == nil && t.renameSource == nil && t.windowSource == nil
	if materialized {
		if index >= int64(len(t.rows)) {
			return Value{}, ErrListIndexOutOfRange
		}
		return t.rows[index], nil
	}
	iterator, err := t.Iterate()
	if err != nil {
		return Value{}, err
	}
	defer func() {
		if closeErr := invokeTableIteratorClose(iterator); closeErr != nil {
			resultErr = appendTableIteratorCloseError(resultErr, fmt.Errorf("table row iterator close: %w", closeErr))
		}
		if resultErr != nil {
			result = Value{}
		}
	}()
	for position := int64(0); ; position++ {
		if err := context.HostContext().Err(); err != nil {
			return Value{}, err
		}
		row, ok, nextErr := invokeTableIteratorNext(iterator, context)
		if nextErr != nil {
			return Value{}, nextErr
		}
		if !ok {
			return Value{}, ErrListIndexOutOfRange
		}
		if position == index {
			return row, nil
		}
	}
}

// SelectRowsLazy returns a repeatable lazy filter pipeline. The predicate is
// evaluated only when a consumer requests rows.

func (t *Table) SelectRowsLazy(predicate Value) (*Table, error) {
	if t == nil {
		return nil, fmt.Errorf("nil table")
	}
	if predicate.Kind() != KindFunction {
		return nil, ErrTypeMismatch
	}
	source := t
	predicates := []Value{predicate}
	if t.filterSource != nil {
		source = t.filterSource
		predicates = append(append([]Value(nil), t.filterPredicates...), predicate)
	}
	result, err := NewLazyTable(t.Columns(), func() (TableRowIterator, error) {
		if source.projectionSource != nil {
			inner, err := source.projectionSource.Iterate()
			if err != nil {
				return nil, err
			}
			return &projectFilterTableIterator{inner: inner, names: append([]string(nil), source.projectionNames...), optionalFields: tableOptionalFieldFlags(source.Columns()), predicates: append([]Value(nil), predicates...), indexes: make([]int, len(predicates))}, nil
		}
		iterator, err := source.Iterate()
		if err != nil {
			return nil, err
		}
		return &fusedFilterTableIterator{inner: iterator, predicates: append([]Value(nil), predicates...), indexes: make([]int, len(predicates))}, nil
	})
	if err != nil {
		return nil, err
	}
	// Retain the original input table so later filters rebuild the complete
	// ordered predicate chain exactly once over the same projected row shape.
	result.filterSource = source
	result.filterPredicates = append([]Value(nil), predicates...)
	return result, nil
}

// AddColumnLazy appends a computed column without evaluating the generator
// until a consumer requests the corresponding row.

func (t *Table) AddColumnLazy(name string, generator Value) (*Table, error) {
	return t.AddColumnTypedLazy(name, nil, generator)
}

// AddColumnTypedLazy appends a computed column with an optional structured
// output type. The schema validator checks each generated value on consumption.

func (t *Table) AddColumnTypedLazy(name string, columnType *semantic.Type, generator Value) (*Table, error) {
	if t == nil {
		return nil, fmt.Errorf("nil table")
	}
	if name == "" {
		return nil, fmt.Errorf("column name must not be empty")
	}
	if generator.Kind() != KindFunction {
		return nil, ErrTypeMismatch
	}
	for _, column := range t.columns {
		if column.Name == name {
			return nil, fmt.Errorf("duplicate table column %q", name)
		}
	}
	column := TableColumn{Name: name, TypeName: "any"}
	if columnType != nil {
		copied := cloneType(*columnType)
		column.Type = &copied
		column.TypeName = copied.String()
	}
	columns := append(t.Columns(), column)
	return NewLazyTable(columns, func() (TableRowIterator, error) {
		source, err := t.Iterate()
		if err != nil {
			return nil, err
		}
		return &transformTableIterator{inner: source, label: "Table.AddColumn", transform: func(row Value, context *EvaluationContext) (Value, error) {
			value, err := invokeTableIteratorCallback(generator, row, context, "Table.AddColumn generator")
			if err != nil {
				return Value{}, err
			}
			// Enforce the declared output contract at the generator boundary.
			// In particular, a non-nullable primitive must not silently accept
			// an explicit NullValue merely because the row is assembled lazily.
			if column.Type != nil {
				matches, typeErr := valueMatchesType(value, *column.Type, context)
				if typeErr != nil {
					return Value{}, fmt.Errorf("Table.AddColumn column %q: %w", name, typeErr)
				}
				if !matches {
					return Value{}, fmt.Errorf("Table.AddColumn column %q: value does not conform to %s: %w", name, column.Type.String(), ErrTypeMismatch)
				}
			}
			fields, err := row.FieldsWithContext(context)
			if err != nil {
				return Value{}, err
			}
			fields = append(fields, RecordField{Name: name, Value: value})
			return RecordValue(fields...)
		}}, nil
	})
}

// TableColumnTransform describes a per-cell transform and optional output type.

type TableColumnTransform struct {
	Column   string
	Function Value
	TypeName string
	Type     *semantic.Type
}

func applyTransformOutputType(column *TableColumn, operation TableColumnTransform) {
	if operation.Type != nil {
		copied := cloneType(*operation.Type)
		column.Type = &copied
		column.TypeName = copied.String()
		return
	}
	if operation.TypeName != "" {
		column.TypeName = operation.TypeName
		inferred := semanticTypeFromName(operation.TypeName)
		if inferred.Kind != semantic.TypeUnknown {
			column.Type = typePointer(inferred)
		} else {
			column.Type = nil
		}
		return
	}
	column.TypeName = "any"
	column.Type = typePointer(semantic.AnyType())
}

// TransformColumnsLazy preserves the original MissingField.Error behavior.

func (t *Table) TransformColumnsLazy(operations []TableColumnTransform, defaultTransform Value) (*Table, error) {
	return t.TransformColumnsWithMissingFieldLazy(operations, defaultTransform, 0)
}

// TransformColumnsWithMissingFieldLazy applies cell transformations without
// opening the source iterator. MissingField.Ignore skips absent operations;
// MissingField.UseNull appends optional null-valued columns before transforming.

func (t *Table) TransformColumnsWithMissingFieldLazy(operations []TableColumnTransform, defaultTransform Value, missingMode int64) (*Table, error) {
	if t == nil {
		return nil, fmt.Errorf("nil table")
	}
	if missingMode < 0 || missingMode > 2 {
		return nil, fmt.Errorf("Table.TransformColumns: invalid missing-field mode %d", missingMode)
	}
	if defaultTransform.Kind() != KindInvalid && defaultTransform.Kind() != KindNull && defaultTransform.Kind() != KindFunction {
		return nil, ErrTypeMismatch
	}
	byName := make(map[string]TableColumnTransform, len(operations))
	seenOperations := make(map[string]struct{}, len(operations))
	columns := t.Columns()
	columnIndex := make(map[string]int, len(columns))
	for i, column := range columns {
		columnIndex[column.Name] = i
	}
	missingNames := make([]string, 0)
	for _, operation := range operations {
		if operation.Column == "" {
			return nil, fmt.Errorf("transform column name must not be empty")
		}
		if operation.Function.Kind() != KindFunction {
			return nil, ErrTypeMismatch
		}
		// Duplicate operations are invalid regardless of MissingField mode.
		// In particular, Ignore must not silently accept repeated references
		// to a column that is absent from the input schema.
		if _, exists := seenOperations[operation.Column]; exists {
			return nil, fmt.Errorf("duplicate transform column %q", operation.Column)
		}
		seenOperations[operation.Column] = struct{}{}
		index, found := columnIndex[operation.Column]
		if !found {
			switch missingMode {
			case 0:
				return nil, fmt.Errorf("unknown transform column %q", operation.Column)
			case 1:
				continue
			case 2:
				column := TableColumn{Name: operation.Column, TypeName: "any", Type: typePointer(semantic.AnyType()), Optional: true}
				applyTransformOutputType(&column, operation)
				columnIndex[operation.Column] = len(columns)
				columns = append(columns, column)
				missingNames = append(missingNames, operation.Column)
			}
		} else {
			applyTransformOutputType(&columns[index], operation)
		}
		byName[operation.Column] = operation
	}
	// A default callback transforms every non-explicitly-selected column.
	// Since its return type is not declared, those columns must be widened.
	if defaultTransform.Kind() == KindFunction {
		for i := range columns {
			if _, explicitlyTyped := byName[columns[i].Name]; explicitlyTyped {
				continue
			}
			columns[i].TypeName = "any"
			columns[i].Type = typePointer(semantic.AnyType())
		}
	}
	result, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		source, openErr := t.Iterate()
		if openErr != nil {
			return nil, openErr
		}
		return &transformColumnsTableIterator{
			inner:            source,
			operations:       byName,
			defaultTransform: defaultTransform,
			missingNames:     missingNames,
		}, nil
	})
	if err != nil {
		return nil, err
	}
	result.planOperation = "TransformColumns"
	result.planDetails = fmt.Sprintf("operations=%d, missingField=%d", len(byName), missingMode)
	result.planSources = []*Table{t}
	return result, nil
}

// tableRecordsListState adapts a repeatable table iterator to the cached,
// index-based list generator. If a transient evaluation failure closes the
// iterator, the next request reopens it and replays the already-cached prefix.

type tableRecordsListState struct {
	cleanupMu sync.Mutex
	table     *Table
	iterator  TableRowIterator
	index     int64
	closed    bool
	closeErr  error
}

// diagnosticSnapshot renders at most limit rows through an independent
// traversal so that diagnostics never advance or disturb the adapter's
// committed cursor. It reports false when the table cannot be bounded within
// the limit or when the traversal fails.

func (s *tableRecordsListState) diagnosticSnapshot(limit int) ([]Value, bool) {
	if s == nil || s.table == nil || s.closed || limit <= 0 {
		return nil, false
	}
	context := NewEvaluationContext()
	iterator, err := s.table.Iterate()
	if err != nil {
		return nil, false
	}
	defer func() { _ = invokeTableIteratorClose(iterator) }()
	values := make([]Value, 0, limit)
	for len(values) <= limit {
		row, ok, nextErr := invokeTableIteratorNext(iterator, context)
		if nextErr != nil {
			return nil, false
		}
		if !ok {
			return values, true
		}
		values = append(values, row)
	}
	return nil, false
}

func (s *tableRecordsListState) closeIterator() error {
	s.cleanupMu.Lock()
	defer s.cleanupMu.Unlock()
	return s.closeIteratorLocked()
}

func (s *tableRecordsListState) closeIteratorLocked() error {
	// Retain a child whose cleanup is still pending so a later list request
	// can retry Close. Completed failures are detached and cached by the
	// shared helper, while retryable failures remain attempt-local.
	attemptErr := closeTableIteratorOnceAttempt(&s.iterator, &s.closeErr)
	return joinTableIteratorCloseErrors(s.closeErr, attemptErr)
}

// retryPendingClose is called after the list generator has published a
// permanent callback failure. It serializes with ordinary adapter cleanup so
// concurrent failed-list reads cannot Close the retained child simultaneously.

func (s *tableRecordsListState) retryPendingClose() error {
	if s == nil {
		return nil
	}
	s.cleanupMu.Lock()
	defer s.cleanupMu.Unlock()
	if !s.closed || s.iterator == nil {
		return nil
	}
	// The first Close may have been initiated while Next was unwinding.
	// Clear that one-shot provenance before retrying the retained child;
	// otherwise a validating/fused wrapper can spend this call publishing
	// the old handoff instead of reaching the source Close again.
	clearTableIteratorCloseAttemptedFromNext(s.iterator)
	return s.closeIteratorLocked()
}

// fail closes the active traversal before classifying the failure. A
// transient evaluation error is retryable only when cleanup also succeeded;
// otherwise the close failure makes the adapter terminal.

func (s *tableRecordsListState) fail(err error) error {
	closeErr := s.closeIterator()
	if closeErr != nil {
		s.closed = true
		s.table = nil
		return joinTableIteratorCloseErrors(err, fmt.Errorf("Table.ToRecords iterator close: %w", closeErr))
	}
	if isTransientEvaluationError(err) {
		return err
	}
	s.closed = true
	s.table = nil
	return err
}

func (s *tableRecordsListState) next(context *EvaluationContext, requested int64) (Value, bool, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	if requested != s.index {
		return Value{}, false, fmt.Errorf("Table.ToRecords list cursor mismatch: requested %d, current %d", requested, s.index)
	}
	if s.closed {
		// A completed close failure is reported by the operation that made
		// the adapter terminal, but must not be replayed as a new failure on
		// subsequent list reads. Retain/retry only children whose cleanup is
		// still pending.
		if s.iterator != nil {
			if closeErr := s.closeIterator(); closeErr != nil {
				return Value{}, false, fmt.Errorf("Table.ToRecords iterator close: %w", closeErr)
			}
		}
		return Value{}, false, nil
	}
	if s.iterator == nil {
		iterator, err := s.table.Iterate()
		if err != nil {
			return Value{}, false, s.fail(err)
		}
		s.iterator = iterator
		for replayed := int64(0); replayed < s.index; replayed++ {
			_, ok, replayErr := invokeTableIteratorNext(s.iterator, context)
			if replayErr != nil {
				return Value{}, false, s.fail(replayErr)
			}
			if !ok {
				return Value{}, false, s.fail(fmt.Errorf("Table.ToRecords source ended while replaying cached row %d", replayed))
			}
		}
	}
	row, ok, err := invokeTableIteratorNext(s.iterator, context)
	if err != nil {
		return Value{}, false, s.fail(err)
	}
	if !ok {
		if closeErr := s.closeIterator(); closeErr != nil {
			s.closed = true
			s.table = nil
			return Value{}, false, fmt.Errorf("Table.ToRecords iterator close: %w", closeErr)
		}
		s.closed = true
		s.table = nil
		return Value{}, false, nil
	}
	// ToRecords is also a public final-consumer boundary. Operators such as
	// Unpivot explicitly preserve sparse optional fields as part of their public
	// row contract; all other tables normalize omissions before list caching.
	if s.table.preserveSparseOptionalRows {
		s.index++
		return row, true, nil
	}
	rowReservation := newRetainedByteReservation(context)
	normalized, normalizeErr := normalizeTableRowForFinalConsumer(
		s.table.columns, nil, row, int(s.index), context, rowReservation,
	)
	if normalizeErr != nil {
		if releaseErr := rowReservation.Release(); releaseErr != nil {
			normalizeErr = errors.Join(normalizeErr, fmt.Errorf("Table.ToRecords row %d normalization rollback: %w", s.index, releaseErr))
		}
		return Value{}, false, s.fail(normalizeErr)
	}
	rowReservation.Detach()
	s.index++
	return normalized, true, nil
}

// ToRecordsWithContext returns a lazy, repeatable M list. The supplied context
// is intentionally not retained: each list consumer supplies its own context
// when requesting an item, so cancellation and budgets belong to that
// evaluation rather than to list construction.

func (t *Table) ToRecordsWithContext(_ *EvaluationContext) (Value, error) {
	if t == nil {
		return Value{}, fmt.Errorf("nil table")
	}
	state := &tableRecordsListState{table: t}
	// Register cleanup as an explicit terminal-generator retry hook. The
	// callback is independent of the producer function, which is discarded
	// when the first source/cleanup failure becomes cached.
	generator := &listGeneratorData{next: state.next, records: state, retryCleanup: state.retryPendingClose}
	return Value{kind: KindList, listGenerator: generator}, nil
}

// DistinctLazy returns a repeatable, incremental first-occurrence-preserving
// distinct pipeline. When keyColumns is supplied, only those columns define
// equality; otherwise the complete table schema is used. Scalar keys use a
// hash index and composite keys use semantic equality.

func (t *Table) DistinctLazy(keyColumns ...string) (*Table, error) {
	return t.distinctLazy(keyColumns, Value{})
}

// DistinctLazyWithComparer applies an M comparer to complete row records.
// Comparer-based distinct uses a retained linear index because arbitrary
// comparers do not provide a compatible hash function.

func (t *Table) DistinctLazyWithComparer(comparer Value) (*Table, error) {
	if comparer.Kind() != KindFunction {
		return nil, fmt.Errorf("Table.Distinct comparer must be a function")
	}
	return t.distinctLazy(nil, comparer)
}

func (t *Table) distinctLazy(keyColumns []string, comparer Value) (*Table, error) {
	if t == nil {
		return nil, fmt.Errorf("nil table")
	}
	keys := tableColumnNameList(t.Columns())
	if comparer.Kind() == KindFunction {
		keys = nil
	}
	if len(keyColumns) > 0 {
		keys = append([]string(nil), keyColumns...)
	}
	available := make(map[string]struct{}, len(t.Columns()))
	for _, column := range t.Columns() {
		available[column.Name] = struct{}{}
	}
	seenKeys := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		if _, exists := available[key]; !exists {
			return nil, fmt.Errorf("Table.Distinct: key column %q does not exist", key)
		}
		if _, duplicate := seenKeys[key]; duplicate {
			return nil, fmt.Errorf("Table.Distinct: duplicate key column %q", key)
		}
		seenKeys[key] = struct{}{}
	}
	result, err := NewLazyTable(t.Columns(), func() (TableRowIterator, error) {
		// Filter -> Project -> Distinct predicates observe source rows, while
		// distinct keys are computed from the projected output schema.
		if t.projectionSource != nil && t.projectionSource.filterSource != nil {
			projected := t
			filtered := t.projectionSource
			inner := &deferredTableIterator{table: filtered.filterSource}
			return &filterThenProjectDistinctTableIterator{
				inner:       inner,
				predicates:  append([]Value(nil), filtered.filterPredicates...),
				indexes:     make([]int, len(filtered.filterPredicates)),
				names:       append([]string(nil), projected.projectionNames...),
				outputNames: tableColumnNameList(projected.Columns()),
				distinct:    distinctTableIterator{keyNames: keys, comparer: comparer, seen: make(map[string]struct{})},
			}, nil
		}
		// Project -> Filter -> Distinct predicates observe projected rows.
		if t.filterSource != nil && t.filterSource.projectionSource != nil {
			filtered := t.filterSource
			projected := filtered.projectionSource
			inner := &deferredTableIterator{table: projected}
			return &filterProjectDistinctTableIterator{
				inner:      inner,
				names:      append([]string(nil), filtered.projectionNames...),
				predicates: append([]Value(nil), t.filterPredicates...),
				indexes:    make([]int, len(t.filterPredicates)),
				distinct:   distinctTableIterator{keyNames: keys, comparer: comparer, seen: make(map[string]struct{})},
			}, nil
		}
		if t.projectionSource != nil {
			source := &deferredTableIterator{table: t.projectionSource}
			return &projectDistinctTableIterator{
				inner:    source,
				names:    append([]string(nil), t.projectionNames...),
				distinct: distinctTableIterator{keyNames: keys, comparer: comparer, seen: make(map[string]struct{})},
			}, nil
		}
		source := &deferredTableIterator{table: t}
		return &distinctTableIterator{inner: source, keyNames: keys, comparer: comparer, seen: make(map[string]struct{})}, nil
	})
	if err != nil {
		return nil, err
	}
	result.distinctSource = t
	return result, nil
}

func invokeTableDistinctComparer(comparer, left, right Value, context *EvaluationContext, reservations *[]*retainedByteReservation) (equal bool, resultErr error) {
	// Comparers are user-provided M/native callbacks. Contain panics at this
	// runtime boundary so one faulty callback becomes a normal iterator error.
	// Returned callback errors are retryable; a recovered panic remains terminal.
	defer func() {
		if recovered := recover(); recovered != nil {
			equal = false
			resultErr = fmt.Errorf("Table.Distinct comparer panicked: %v", recovered)
		}
	}()
	if context == nil {
		context = NewEvaluationContext()
	}
	// A Distinct comparer is a stateful decision point: the caller commits the
	// returned boolean into pendingDuplicate/hasPendingDecision immediately
	// after this call and only then observes cancellation. Defer the
	// post-callback cancellation check so the decision is not discarded, the
	// same way List.Generate publishes its computed state.
	restore := context.deferPostCancellationForCallback()
	defer restore()
	// Callback argument accounting is permanent for the EvaluationContext
	// that admitted the comparer invocation. Only the hash/fallback index is
	// iterator-owned and transferable; moving callback charges with that index
	// would re-home work already performed by the original caller.
	if err := reserveCallbackArgumentBytes(context, 2, "Table.Distinct comparer"); err != nil {
		return false, err
	}
	arguments := [2]Value{left, right}
	result, err := invokeHostFunction(comparer, arguments[:], context)
	if err != nil {
		// A returned comparer error is an interrupted decision, not a committed
		// comparison result. Keep the candidate and replay the comparer on the
		// next demand; panics remain terminal in the recovery above.
		return false, fmt.Errorf("%w: %w", errTableDistinctComparerRetry, err)
	}
	value, ok := result.Logical()
	if !ok {
		return false, fmt.Errorf("Table.Distinct comparer must return a logical value")
	}
	return value, nil
}

var errDistinctReservationReleaseRecovered = fmt.Errorf(
	"%w: %w",
	ErrTableRetainedResourceCleanup,
	errors.New("Distinct retained resource release recovered"),
)

type distinctTableIterator struct {
	inner                        TableRowIterator
	keyNames                     []string
	comparer                     Value
	seen                         map[string]struct{}
	fallback                     []Value // structural tuples containing only the selected key values
	stats                        *TableExecutionStats
	nodeID                       string
	initialized                  bool
	closed                       bool
	index                        uint64
	pendingRow                   Value
	hasPendingRow                bool
	pendingSourceRowOwned        bool
	publishedRowOwned            bool
	pendingKeep                  bool
	hasPendingKeep               bool
	closeErr                     error
	terminalErr                  error
	pendingChildErr              error
	closedResultErr              error
	pendingKey                   string
	pendingKeyHashable           bool
	pendingCompositeKey          Value
	hasPendingCompositeKey       bool
	hasPendingKey                bool
	fallbackCursor               int
	pendingDuplicate             bool
	hasPendingDecision           bool
	pendingEquality              *valueEqualityState
	resourceReservation          *retainedByteReservation
	callbackArgumentReservations []*retainedByteReservation
	resourceReleaseErr           error
	resourceReleaseHistoryErr    error
	skipChildCloseOnce           bool
	closeResultErr               error
}

func (it *distinctTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	return it.next(context, false)
}

func (it *distinctTableIterator) nextOwned(context *EvaluationContext) (Value, bool, error) {
	return it.next(context, true)
}

func (it *distinctTableIterator) next(context *EvaluationContext, ownSource bool) (Value, bool, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	// Pending/closed diagnostics take precedence over caller cancellation.
	if it.closed {
		err, _ := tableIteratorClosedNextResult(context, true, it.terminalErr, it.closeErr, it.pendingChildErr, it.resourceReleaseErr, &it.closedResultErr)
		return Value{}, false, err
	}
	if it.publishedRowOwned {
		return Value{}, false, fmt.Errorf("previous owned Distinct row reservation was not released")
	}
	if err := context.HostContext().Err(); err != nil {
		return Value{}, false, err
	}
	started := time.Now()
	defer func() {
		if it.stats != nil {
			it.stats.addOperatorElapsedAtNode("Distinct", it.nodeID, time.Since(started))
		}
	}()

	// Retained indexes belong to the context currently driving this iterator.
	// Transfer the complete existing balance before any retry/EOF path can
	// bypass a subsequent positive reservation.
	if err := it.reserveResource(context, tableResourceDistinctHashIndex, 0); err != nil {
		if isTransientEvaluationError(err) {
			return Value{}, false, err
		}
		return Value{}, false, it.finish(err)
	}
	if err := it.initialize(context); err != nil {
		if isTransientEvaluationError(err) {
			return Value{}, false, err
		}
		return Value{}, false, it.finish(err)
	}
	for {
		if err := context.HostContext().Err(); err != nil {
			if isTransientEvaluationError(err) {
				return Value{}, false, err
			}
			return Value{}, false, it.finish(err)
		}
		if !it.hasPendingRow {
			var row Value
			var ok bool
			var err error
			if ownSource {
				row, ok, err = invokeTableIteratorNextOwned(it.inner, context)
			} else {
				row, ok, err = invokeTableIteratorNext(it.inner, context)
			}
			if err != nil {
				if isTransientEvaluationError(err) {
					return Value{}, false, err
				}
				return Value{}, false, it.finish(err)
			}
			if !ok {
				closeErr := it.Close()
				pending, stateErr := tableIteratorCleanupPendingSafely(it)
				if pending || stateErr != nil {
					cleanupErr := errors.Join(closeErr, stateErr)
					if cleanupErr == nil {
						cleanupErr = errors.Join(
							tableIteratorPendingCloseDiagnostic(it),
							tableIteratorDeferredCleanupError{},
						)
					}
					// EOF is durable, but this Close attempt is not. Mark the
					// result as cleanup-only so semantic parents can advance
					// exactly one owner boundary without treating it as a read
					// failure or recursively draining the whole chain.
					return Value{}, false, joinCleanupOnlyError{err: cleanupErr}
				}
				return Value{}, false, closeErr
			}
			it.pendingRow = row
			it.hasPendingRow = true
			_, it.pendingSourceRowOwned = it.inner.(ownedTableIterator)
			if !ownSource {
				it.pendingSourceRowOwned = false
			}
		}
		// An upstream iterator may cancel the consumer while returning a row.
		// Keep the row and its source ownership checkpoint until retry.
		if err := context.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
		if !it.hasPendingKeep {
			keep, err := it.accept(it.pendingRow, context)
			if err != nil {
				if isTransientEvaluationError(err) {
					return Value{}, false, err
				}
				return Value{}, false, it.finish(err)
			}
			it.pendingKeep = keep
			it.hasPendingKeep = true
		}
		// The Distinct decision is committed before source-row refund. Keep it
		// checkpointed if cancellation or a transient refund failure intervenes.
		if err := context.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
		keep := it.pendingKeep
		if it.pendingSourceRowOwned {
			if keep && ownSource {
				it.publishedRowOwned = true
				it.pendingSourceRowOwned = false
			} else {
				if err := releaseOwnedTableIteratorRow(it.inner); err != nil {
					return Value{}, false, fmt.Errorf("Table.Distinct source row release: %w", err)
				}
				it.pendingSourceRowOwned = false
			}
		}
		row := it.pendingRow
		it.pendingRow = Value{}
		it.hasPendingRow = false
		it.pendingKeep = false
		it.hasPendingKeep = false
		if keep {
			return row, true, nil
		}
	}
}

func (it *distinctTableIterator) finish(err error) error {
	var cleanupOnlyErr joinCleanupOnlyError
	if errors.As(err, &cleanupOnlyErr) {
		return err
	}
	it.terminalErr = tableIteratorStableTerminalError(it.inner)
	if it.terminalErr == nil {
		it.terminalErr = err
	}
	if hasTableIteratorCloseAttempted(it.inner) {
		if pending, _ := tableIteratorCleanupPendingSafely(it.inner); pending {
			it.skipChildCloseOnce = true
			it.pendingChildErr = removeTableIteratorCloseCause(
				err,
				tableIteratorStableTerminalError(it.inner),
			)
		}
	}
	// Close reports cleanup diagnostics only. Preserve the full operation plus
	// cleanup aggregate separately for this and subsequent Next calls.
	_ = it.Close()
	return cacheTableIteratorResult(&it.closedResultErr,
		aggregateTableIteratorClosedResult(it.terminalErr, it.closeErr, it.pendingChildErr, it.resourceReleaseErr))
}

func (it *distinctTableIterator) initialize(context *EvaluationContext) error {
	if it.initialized {
		return nil
	}
	// tableHashIndexBaseBytes is the reservation for the index itself, so the
	// map that backs it must be allocated on the same boundary. Constructors
	// pre-seed the map; initializing here keeps a directly built iterator from
	// assigning into a nil index.
	if err := it.reserveResource(context, tableResourceDistinctHashIndex, tableHashIndexBaseBytes); err != nil {
		return err
	}
	if it.seen == nil {
		it.seen = make(map[string]struct{})
	}
	it.initialized = true
	return nil
}

func (it *distinctTableIterator) accept(row Value, context *EvaluationContext) (bool, error) {
	rowIndex := it.index
	commit := func(keep bool) (bool, error) {
		it.index++
		if it.stats != nil {
			stats := TableOperatorStats{RowsIn: 1}
			if keep {
				stats.RowsOut = 1
			} else {
				stats.RowsRejected = 1
			}
			it.stats.addOperatorAtNode("Distinct", it.nodeID, stats)
		}
		it.pendingKey = ""
		it.pendingKeyHashable = false
		it.hasPendingKey = false
		it.pendingCompositeKey = Value{}
		it.hasPendingCompositeKey = false
		it.fallbackCursor = 0
		it.pendingDuplicate = false
		it.hasPendingDecision = false
		it.pendingEquality = nil
		return keep, nil
	}
	if it.hasPendingDecision {
		if err := context.HostContext().Err(); err != nil {
			return false, err
		}
		return commit(!it.pendingDuplicate)
	}
	if !it.hasPendingKey {
		key, hashable, err := tableRowKey(row, it.keyNames, context)
		if it.comparer.Kind() == KindFunction {
			key, hashable, err = "", false, nil
		}
		if err != nil {
			return false, fmt.Errorf("Table.Distinct row %d: %w", rowIndex, err)
		}
		it.pendingKey = key
		it.pendingKeyHashable = hashable
		it.hasPendingKey = true
	}
	if !it.pendingKeyHashable && !it.hasPendingCompositeKey {
		key := row
		var err error
		if it.comparer.Kind() != KindFunction {
			key, err = tableRowKeyValue(row, it.keyNames, context)
		}
		if err != nil {
			return false, fmt.Errorf("Table.Distinct row %d: %w", rowIndex, err)
		}
		it.pendingCompositeKey = key
		it.hasPendingCompositeKey = true
	}
	if it.pendingKeyHashable {
		if _, exists := it.seen[it.pendingKey]; exists {
			it.pendingDuplicate = true
			it.hasPendingDecision = true
			if err := context.HostContext().Err(); err != nil {
				return false, err
			}
			return commit(false)
		}
		charge := distinctHashIndexKeyEntryBytes(it.pendingKey)
		if err := it.reserveResource(context, tableResourceDistinctHashIndex, charge); err != nil {
			return false, err
		}
		it.seen[it.pendingKey] = struct{}{}
		it.pendingDuplicate = false
		it.hasPendingDecision = true
		if err := context.HostContext().Err(); err != nil {
			return false, err
		}
		return commit(true)
	}
	for it.fallbackCursor < len(it.fallback) {
		if err := context.HostContext().Err(); err != nil {
			return false, err
		}
		if it.stats != nil {
			it.stats.addOperatorAtNode("Distinct", it.nodeID, TableOperatorStats{DistinctFallbackComparisons: 1})
		}
		if it.comparer.Kind() != KindFunction && it.pendingEquality == nil {
			it.pendingEquality = newValueEqualityState(it.pendingCompositeKey, it.fallback[it.fallbackCursor])
		}
		var equal bool
		var compareErr error
		if it.comparer.Kind() == KindFunction {
			equal, compareErr = invokeTableDistinctComparer(it.comparer, it.pendingCompositeKey, it.fallback[it.fallbackCursor], context, &it.callbackArgumentReservations)
		} else {
			equal, compareErr = it.pendingEquality.Next(context)
		}
		if compareErr != nil {
			return false, fmt.Errorf("Table.Distinct row %d: %w", rowIndex, compareErr)
		}
		if it.pendingEquality != nil {
			// The transient comparison owns retained frames for the whole scan.
			// Drop them as soon as the decision is known, otherwise the charge
			// survives every later row and is only refunded at Close.
			if closeErr := it.pendingEquality.Close(); closeErr != nil {
				return false, fmt.Errorf("Table.Distinct row %d: %w", rowIndex, closeErr)
			}
			it.pendingEquality = nil
		}
		it.fallbackCursor++
		if err := context.HostContext().Err(); err != nil {
			if equal {
				it.pendingDuplicate = true
				it.hasPendingDecision = true
			}
			return false, err
		}
		if equal {
			it.pendingDuplicate = true
			it.hasPendingDecision = true
			return commit(false)
		}
	}
	nextCapacity, slackBytes := tableSliceGrowthSlack(cap(it.fallback), len(it.fallback)+1, int64(unsafe.Sizeof(Value{})))
	retainedBytes := distinctFallbackEntryBytes + slackBytes
	if err := it.reserveResource(context, tableResourceDistinctFallback, retainedBytes); err != nil {
		return false, err
	}
	if len(it.fallback) == cap(it.fallback) {
		grown := make([]Value, len(it.fallback), nextCapacity)
		copy(grown, it.fallback)
		it.fallback = grown
	}
	it.fallback = append(it.fallback, it.pendingCompositeKey)
	it.pendingDuplicate = false
	it.hasPendingDecision = true
	if err := context.HostContext().Err(); err != nil {
		return false, err
	}
	return commit(true)
}

// projectDistinctTableIterator fuses a projection directly into Distinct.
// It constructs only the projected record needed for the output and hashes
// that record, preserving the semantics of Project(...).Distinct().

type projectDistinctTableIterator struct {
	inner                      TableRowIterator
	names                      []string
	distinct                   distinctTableIterator
	stats                      *TableExecutionStats
	index                      int
	closed                     bool
	pendingRow                 Value
	hasPendingRow              bool
	pendingSourceRowOwned      bool
	publishedRowOwned          bool
	pendingKeep                bool
	hasPendingKeep             bool
	pendingProjected           Value
	hasProjected               bool
	pendingFields              []RecordField
	projectionCursor           int
	closeErr                   error
	terminalErr                error
	pendingChildErr            error
	closedResultErr            error
	closeResultErr             error
	closedResultIgnoresContext bool
}

func (it *projectDistinctTableIterator) resetPending() {
	it.pendingRow = Value{}
	it.hasPendingRow = false
	it.pendingKeep = false
	it.hasPendingKeep = false
	it.pendingProjected = Value{}
	it.hasProjected = false
	it.pendingFields = nil
	it.projectionCursor = 0
}

func (it *projectDistinctTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	return it.next(context, false)
}

func (it *projectDistinctTableIterator) nextOwned(context *EvaluationContext) (Value, bool, error) {
	return it.next(context, true)
}

func (it *projectDistinctTableIterator) next(context *EvaluationContext, ownSource bool) (Value, bool, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	// Pending/closed diagnostics take precedence over caller cancellation.
	if it.closed {
		err, _ := tableIteratorClosedNextResult(context, true, it.terminalErr, it.closeErr, it.pendingChildErr, it.distinct.resourceReleaseErr, &it.closedResultErr)
		return Value{}, false, err
	}
	// A parent-held projected row can keep the upstream Join subtree alive
	// without calling its Next on retry. Move every retained child reservation
	// before cancellation checks or pending-row fast paths bypass that child.
	if err := transferTableIteratorRetainedReservations(it.inner, context, it.distinct.resourceReservation); err != nil {
		if isTransientEvaluationError(err) {
			return Value{}, false, err
		}
		return Value{}, false, it.fail(err)
	}
	if err := context.HostContext().Err(); err != nil {
		return Value{}, false, err
	}

	started := time.Now()
	defer func() {
		if it.stats != nil {
			elapsed := time.Since(started)
			it.stats.addOperatorElapsed("Project", elapsed)
			it.stats.addOperatorElapsed("Distinct", elapsed)
		}
	}()
	// A comparer may have completed its decision immediately before
	// cancellation. Its callback tuple remains retained by Distinct even
	// though the pending decision prevents the comparer from being invoked
	// again; move that tuple with the retained index before committing it.
	if err := it.distinct.transferRetainedResources(context); err != nil {
		if isTransientEvaluationError(err) {
			return Value{}, false, err
		}
		return Value{}, false, it.fail(err)
	}
	// The fused wrapper owns the same retained distinct index. The atomic
	// handoff above has already rebound it; this call preserves the ordinary
	// resource/statistics path and is a zero-delta no-op for the same owner.
	if err := it.distinct.reserveResource(context, tableResourceDistinctHashIndex, 0); err != nil {
		if isTransientEvaluationError(err) {
			return Value{}, false, err
		}
		return Value{}, false, it.fail(err)
	}
	if err := it.distinct.initialize(context); err != nil {
		if isTransientEvaluationError(err) {
			return Value{}, false, err
		}
		return Value{}, false, it.fail(err)
	}
	for {
		if err := context.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
		if !it.hasPendingRow {
			row, ok, err := invokeTableIteratorNextOwned(it.inner, context)
			if err != nil {
				if isTransientEvaluationError(err) {
					return Value{}, false, err
				}
				return Value{}, false, it.fail(err)
			}
			if !ok {
				return Value{}, false, it.Close()
			}
			it.pendingRow = row
			it.hasPendingRow = true
			_, it.pendingSourceRowOwned = it.inner.(ownedTableIterator)
			if it.stats != nil {
				it.stats.addOperator("Project", TableOperatorStats{RowsIn: 1})
			}
		}
		// Do not begin projection or distinct-key work after source-side cancellation.
		if err := context.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
		if !it.hasProjected {
			if it.pendingFields == nil {
				it.pendingFields = make([]RecordField, 0, len(it.names))
				it.projectionCursor = 0
			}
			for it.projectionCursor < len(it.names) {
				name := it.names[it.projectionCursor]
				value, found, fieldErr := it.pendingRow.FieldWithContext(name, context)
				if fieldErr != nil {
					if isTransientEvaluationError(fieldErr) {
						return Value{}, false, fieldErr
					}
					return Value{}, false, it.fail(fieldErr)
				}
				if !found {
					return Value{}, false, it.fail(fmt.Errorf("Table.SelectColumns row: missing column %q", name))
				}
				it.pendingFields = append(it.pendingFields, RecordField{Name: name, Value: value})
				it.projectionCursor++
			}
			projected, err := RecordValue(it.pendingFields...)
			if err != nil {
				return Value{}, false, it.fail(err)
			}
			it.pendingProjected = projected
			it.hasProjected = true
			if it.stats != nil {
				it.stats.addOperator("Project", TableOperatorStats{RowsOut: 1})
			}
		}
		keep := it.pendingKeep
		if !it.hasPendingKeep {
			var err error
			keep, err = it.distinct.accept(it.pendingProjected, context)
			if err != nil {
				if isTransientEvaluationError(err) {
					return Value{}, false, err
				}
				return Value{}, false, it.fail(err)
			}
			// Distinct commits its index decision before source-row release.
			// Cache that decision so a retryable refund never replays the row
			// as a duplicate or invokes a comparer twice.
			it.pendingKeep = keep
			it.hasPendingKeep = true
		}
		// The projected record has forced every selected source field. Its
		// independent value graph can now outlive the source row slot. Keep
		// ownership only when the caller explicitly requested an owned row;
		// otherwise refund it before publishing or skipping this result.
		if it.pendingSourceRowOwned {
			if keep && ownSource {
				it.publishedRowOwned = true
				it.pendingSourceRowOwned = false
			} else {
				if err := releaseOwnedTableIteratorRow(it.inner); err != nil {
					return Value{}, false, fmt.Errorf("Table.SelectColumns Distinct source row release: %w", err)
				}
				it.pendingSourceRowOwned = false
			}
		}
		projected := it.pendingProjected
		it.resetPending()
		if keep {
			return projected, true, nil
		}
		it.index++
	}
}

func (it *projectDistinctTableIterator) fail(err error) error {
	it.terminalErr = err
	// Explicit Close reports cleanup diagnostics only; preserve the complete
	// operation-plus-cleanup aggregate for Next and its later replays.
	_ = it.Close()
	return cacheTableIteratorResult(&it.closedResultErr,
		aggregateTableIteratorClosedResult(it.terminalErr, it.closeErr, it.pendingChildErr, it.distinct.resourceReleaseErr))
}

func (it *projectDistinctTableIterator) tableIteratorCleanupPending() bool {
	childPending, childStateErr := tableIteratorCleanupPendingSafely(it.inner)
	return childPending || childStateErr != nil || it.pendingSourceRowOwned || it.publishedRowOwned ||
		it.distinct.resourceReservation != nil || it.distinct.pendingEquality != nil || len(it.distinct.callbackArgumentReservations) > 0
}

func (it *projectDistinctTableIterator) tableIteratorNextErrorIsRetryable() bool {
	return it != nil && !it.closed && (it.hasPendingRow || it.hasProjected || it.hasPendingKeep ||
		it.pendingSourceRowOwned || it.distinct.pendingEquality != nil ||
		len(it.distinct.callbackArgumentReservations) > 0 || tableIteratorHasRetryableNextError(it.inner))
}

func (it *projectDistinctTableIterator) releasePublishedRowReservation() error {
	if !it.publishedRowOwned {
		return nil
	}
	if err := releaseOwnedTableIteratorRow(it.inner); err != nil {
		return err
	}
	it.publishedRowOwned = false
	return nil
}

func (it *projectDistinctTableIterator) Close() error {
	// The fused wrapper and its Distinct state can retain diagnostic aliases
	// after the underlying Close attempt has completed. Check both cleanup
	// owners rather than treating a non-nil alias as pending work. Keep retrying
	// whenever either owner reports pending state or its probe is inconclusive;
	// a settled Close replays cleanup diagnostics, not the earlier Next error.
	if it.closed &&
		!it.pendingSourceRowOwned && !it.publishedRowOwned &&
		it.distinct.resourceReservation == nil && it.distinct.pendingEquality == nil &&
		len(it.distinct.callbackArgumentReservations) == 0 {
		innerPending, innerStateErr := tableIteratorCleanupPendingSafely(it.inner)
		distinctPending, distinctStateErr := tableIteratorCleanupPendingSafely(it.distinct.inner)
		if !innerPending && innerStateErr == nil && !distinctPending && distinctStateErr == nil {
			// A terminal Next may already have published the complete
			// operation-plus-cleanup result. Once all owners are settled,
			// replay that exact snapshot before the cleanup-only Close result.
			if it.closedResultErr != nil {
				return it.closedResultErr
			}
			if it.closeResultErr != nil {
				return it.closeResultErr
			}
			return it.terminalErr
		}
	}
	// A closed Next may have cached an attempt-local cleanup failure before
	// this wrapper's Distinct reservation was successfully refunded. Reaching
	// this point means at least one cleanup owner is still pending, so this
	// explicit Close starts a new retry boundary and must discard that snapshot.
	it.closedResultErr = nil
	sourceOwner := it.inner
	if sourceOwner == nil {
		sourceOwner = it.distinct.inner
	}
	if !it.closed {
		it.closed = true
		it.resetPending()
		it.names = nil
		it.distinct.closed = true
		it.distinct.keyNames = nil
		it.distinct.stats = nil
		it.distinct.nodeID = ""
		it.stats = nil
	}
	it.pendingChildErr = closeTableIteratorOnceAttemptWithNestedStats(&it.inner, &it.closeErr)
	if it.inner == nil {
		// Child Close has completed its reservation cleanup, including a
		// pending or published source row retained by this fused iterator.
		it.pendingSourceRowOwned = false
		it.publishedRowOwned = false
	}
	resourceErr := it.distinct.releaseState()
	// Keep a non-closing source alias reachable while nested Equality still
	// owns retryable cleanup. The source has already received its Close attempt.
	if it.inner == nil && it.distinct.pendingEquality != nil {
		if it.distinct.inner == nil {
			it.distinct.inner = sourceOwner
		}
	} else if it.inner == nil && it.distinct.pendingEquality == nil &&
		it.distinct.resourceReservation == nil && len(it.distinct.callbackArgumentReservations) == 0 {
		it.distinct.inner = nil
	}
	// Explicit Close reports cleanup diagnostics when cleanup failed. If cleanup
	// succeeded, preserve the historical terminal-error handoff. Closed Next
	// calls always reconstruct the complete terminal snapshot.
	closeResult := aggregateTableIteratorClosedResult(nil, it.closeErr, it.pendingChildErr, resourceErr)
	if closeResult == nil {
		closeResult = it.terminalErr
	}
	return cacheTableIteratorResult(&it.closeResultErr, closeResult)
}

func (it *projectDistinctTableIterator) tableIteratorRecoveredReservationCloseDiagnostic() error {
	if it == nil || it.inner != nil {
		return nil
	}
	completed := aggregateTableIteratorClosedResult(nil, it.closeErr, it.pendingChildErr, nil)
	return it.distinct.recoveredReservationCloseDiagnostic(completed)
}

// reserveResource charges memory retained by this iterator and keeps an exact
// owner token so Close can refund it. If a retry switches evaluation contexts,
// acquire the complete new-context balance before releasing the old one.
// transferRetainedResources moves the Distinct index and comparer callback
// tuples as one ownership transaction. A fused retry must not move callback
// arguments first and then fail to move the index, leaving one logical
// Distinct checkpoint split across EvaluationContexts.

func (it *distinctTableIterator) transferRetainedResources(context *EvaluationContext) error {
	if it == nil || context == nil {
		return ErrEvaluationByteLimit
	}
	// Callback argument charges are permanent on their invocation contexts;
	// only the retained hash/fallback index follows the iterator across handoff.
	if it.resourceReservation == nil {
		return nil
	}
	return it.resourceReservation.Transfer(context)
}

func (it *distinctTableIterator) reserveResource(context *EvaluationContext, kind tableResourceKind, bytes int64) error {
	if bytes < 0 {
		return fmt.Errorf("negative Distinct retained resource size: %d", bytes)
	}
	if context == nil {
		return ErrEvaluationByteLimit
	}
	if it.resourceReservation == nil {
		reservation := newRetainedByteReservation(context)
		if err := reservation.Reserve(bytes); err != nil {
			return err
		}
		it.resourceReservation = reservation
	} else if it.resourceReservation.Context() == context {
		if err := it.resourceReservation.Reserve(bytes); err != nil {
			return err
		}
	} else if bytes == 0 {
		// A zero-delta handoff changes only the owner, not the reservation's
		// identity. Callers and fused wrappers may retain this token pointer to
		// observe ownership across cancellation and retry boundaries.
		if err := it.resourceReservation.Transfer(context); err != nil {
			return err
		}
	} else {
		// Reject an unrepresentable combined balance here so callers receive
		// the Distinct resource-domain error rather than the lower-level token
		// overflow. TransferAndReserve still performs the atomic admission and
		// ownership change after this domain-specific size check.
		const maxInt64 = int64(^uint64(0) >> 1)
		retainedBytes := it.resourceReservation.Bytes()
		if retainedBytes > maxInt64-bytes {
			return fmt.Errorf("Distinct retained resource size overflow: retained=%d additional=%d", retainedBytes, bytes)
		}
		// Preserve the reservation token when a context handoff also grows
		// the retained index. Admission and ownership change are one atomic
		// operation, so failure leaves the original token and owner untouched.
		if err := it.resourceReservation.TransferAndReserve(context, bytes); err != nil {
			return err
		}
	}
	if it.stats != nil {
		delta := TableOperatorStats{}
		switch kind {
		case tableResourceDistinctHashIndex:
			delta.DistinctHashIndexBytes = uint64(bytes)
		case tableResourceDistinctFallback:
			delta.DistinctFallbackBytes = uint64(bytes)
		}
		it.stats.addOperatorAtNode("Distinct", it.nodeID, delta)
	}
	return nil
}

// releaseState drops all memory retained solely for duplicate detection.
// It is safe to call more than once and does not close the upstream iterator.

func (it *distinctTableIterator) releaseState() error {
	// A structural fallback comparison can retain its own traversal frames
	// and byte reservation. Close it before dropping the last owner reference;
	// if cleanup fails, keep the state reachable for a later Close retry.
	var cleanupErr error
	if callbackErr := releaseTableIteratorCallbackReservations(&it.callbackArgumentReservations); callbackErr != nil {
		cleanupErr = appendTableIteratorCloseError(cleanupErr, fmt.Errorf("%w: Distinct comparer argument cleanup: %w", ErrTableRetainedResourceCleanup, callbackErr))
	}
	if it.pendingEquality != nil {
		if err := it.pendingEquality.Close(); err != nil {
			cleanupErr = appendTableIteratorCloseError(cleanupErr, fmt.Errorf("%w: Distinct pending equality cleanup: %w", ErrTableRetainedResourceCleanup, err))
		} else {
			it.pendingEquality = nil
		}
	}
	// Keep the reservation token reachable when its refund fails so a later
	// Close can retry it independently of the equality-state cleanup.
	if it.resourceReservation != nil {
		if err := it.resourceReservation.Release(); err != nil {
			releaseErr := fmt.Errorf("%w: Distinct retained resource release: %w", ErrTableRetainedResourceCleanup, err)
			it.resourceReleaseHistoryErr = appendTableIteratorCloseError(it.resourceReleaseHistoryErr, releaseErr)
			cleanupErr = appendTableIteratorCloseError(cleanupErr, releaseErr)
		} else {
			it.resourceReservation = nil
		}
	}
	// A repaired refund is no longer a cleanup failure. Keep its history
	// available only through the parent-facing recovery hook; direct Close
	// reports the current cleanup attempt and independent upstream diagnostics.
	it.resourceReleaseErr = cleanupErr
	// Drop ordinary transient references even if either retained-resource
	// cleanup failed; the corresponding owner objects above remain reachable.
	it.seen = nil
	it.fallback = nil
	it.pendingRow = Value{}
	it.hasPendingRow = false
	it.pendingKey = ""
	it.pendingKeyHashable = false
	it.hasPendingKey = false
	it.pendingCompositeKey = Value{}
	it.hasPendingCompositeKey = false
	it.fallbackCursor = 0
	it.pendingDuplicate = false
	it.hasPendingDecision = false
	it.keyNames = nil
	it.comparer = Value{}
	return it.resourceReleaseErr
}

func (it *distinctTableIterator) recoveredReservationCloseDiagnostic(completedCloseErr error) error {
	if it == nil || it.resourceReservation != nil || it.resourceReleaseHistoryErr == nil {
		return nil
	}
	// The completed aggregate can itself contain only the historical
	// reservation failure from an earlier Close attempt. That history is not
	// an independent child diagnostic and must not cause a recovery marker to
	// be published on an otherwise successful retry.
	if tableIteratorHasIndependentCloseCause(completedCloseErr, it.resourceReleaseHistoryErr) {
		return errors.Join(it.resourceReleaseHistoryErr, errDistinctReservationReleaseRecovered)
	}
	return it.resourceReleaseHistoryErr
}

func (it *distinctTableIterator) tableIteratorRecoveredReservationCloseDiagnostic() error {
	if it == nil || it.inner != nil {
		return nil
	}
	completed := aggregateTableIteratorClosedResult(nil, it.closeErr, it.pendingChildErr, nil)
	return it.recoveredReservationCloseDiagnostic(completed)
}

func (it *distinctTableIterator) tableIteratorCleanupPending() bool {
	childPending, childStateErr := tableIteratorCleanupPendingSafely(it.inner)
	return childPending || childStateErr != nil || it.pendingSourceRowOwned || it.publishedRowOwned ||
		it.resourceReservation != nil || it.pendingEquality != nil || len(it.callbackArgumentReservations) > 0
}

func (it *distinctTableIterator) tableIteratorNextErrorIsRetryable() bool {
	return it != nil && !it.closed && (it.hasPendingRow || it.hasPendingKeep ||
		it.pendingSourceRowOwned || it.pendingEquality != nil || len(it.callbackArgumentReservations) > 0 ||
		tableIteratorHasRetryableNextError(it.inner))
}

func (it *distinctTableIterator) releasePublishedRowReservation() error {
	if !it.publishedRowOwned {
		return nil
	}
	if err := releaseOwnedTableIteratorRow(it.inner); err != nil {
		return fmt.Errorf("Table.Distinct published source row release: %w", err)
	}
	it.publishedRowOwned = false
	return nil
}

func (it *distinctTableIterator) Close() error {
	// Next may already have attempted the child's Close and retained its
	// pointer only as a diagnostic/ownership handle. A non-nil child pointer
	// does not by itself mean cleanup is pending: consult the child's explicit
	// cleanup-state contract before deciding whether another Close can do work.
	// Once every owner is settled, replay cleanup diagnostics when present;
	// otherwise preserve the historical terminal-error Close handoff.
	if it.closed &&
		!it.pendingSourceRowOwned && !it.publishedRowOwned &&
		it.resourceReservation == nil && it.pendingEquality == nil &&
		len(it.callbackArgumentReservations) == 0 {
		childPending, childStateErr := tableIteratorCleanupPendingSafely(it.inner)
		if !childPending && childStateErr == nil {
			// A terminal Next may already have published the complete
			// operation-plus-cleanup result. Once all owners are settled,
			// replay that exact snapshot before the cleanup-only Close result.
			if it.closedResultErr != nil {
				return it.closedResultErr
			}
			if it.closeResultErr != nil {
				return it.closeResultErr
			}
			return it.terminalErr
		}
	}
	// A prior closed Next may have cached an attempt-local cleanup failure.
	// Reaching this point means some cleanup owner is still pending, so this
	// Close is a new retry boundary; discard that snapshot before retrying.
	it.closedResultErr = nil
	if !it.closed {
		it.closed = true
		it.pendingRow = Value{}
		it.hasPendingRow = false
		it.pendingKeep = false
		it.hasPendingKeep = false
		it.keyNames = nil
		it.stats = nil
		it.nodeID = ""
	}
	if it.skipChildCloseOnce {
		it.skipChildCloseOnce = false
	} else {
		it.pendingChildErr = closeTableIteratorOnceAttemptWithNestedStats(&it.inner, &it.closeErr)
	}
	if it.inner == nil {
		it.pendingSourceRowOwned = false
		it.publishedRowOwned = false
	}
	// Retry a failed resource refund without invoking upstream Close twice.
	resourceErr := it.releaseState()
	// Explicit Close reports cleanup diagnostics only. The operation error
	// was already returned by Next; closed Next calls reconstruct the complete
	// terminal snapshot from terminalErr and these cleanup fields.
	closeResult := aggregateTableIteratorClosedResult(nil, it.closeErr, it.pendingChildErr, resourceErr)
	if closeResult == nil {
		closeResult = it.terminalErr
	}
	return cacheTableIteratorResult(&it.closeResultErr, closeResult)
}

func tableColumnNameList(columns []TableColumn) []string {
	names := make([]string, len(columns))
	for i, column := range columns {
		names[i] = column.Name
	}
	return names
}

// tableIteratorShouldCloseOnPreCanceledContext reports whether a composed
// pipeline contains an operator whose contract treats cancellation before any
// row/callback work as terminal. It deliberately does not make cancellation
// terminal for arbitrary source iterators or for pipelines with a saved retry
// checkpoint.

func tableIteratorShouldCloseOnPreCanceledContext(iterator TableRowIterator) bool {
	if iterator == nil {
		return false
	}
	switch it := iterator.(type) {
	case *validatingTableIterator:
		return !it.hasPendingRow &&
			!tableIteratorHasRetryableNextError(it.inner) &&
			tableIteratorShouldCloseOnPreCanceledContext(it.inner)
	case *windowTableIterator:
		return !it.closed && !it.hasPendingRow &&
			!tableIteratorHasRetryableNextError(it.inner) &&
			tableIteratorShouldCloseOnPreCanceledContext(it.inner)
	case *transformTableIterator:
		return !it.closed && !it.hasPendingRow && !it.hasPendingResult &&
			!tableIteratorHasRetryableNextError(it.inner) &&
			tableIteratorShouldCloseOnPreCanceledContext(it.inner)
	case *filterTableIterator:
		if it.closed || it.hasPendingRow || it.hasPendingKeep || it.pendingCallbackArgumentCharged || it.retryableNextErr ||
			tableIteratorHasRetryableNextError(it.inner) {
			return false
		}
		return true
	case *projectFilterTableIterator:
		return !it.closed && !it.hasPendingRow && !it.hasPendingProjected && !it.hasPendingKeep &&
			!tableIteratorHasRetryableNextError(it.inner)
	case *filterProjectTableIterator:
		return !it.closed && !it.hasPendingRow && !it.hasPendingKeep &&
			!tableIteratorHasRetryableNextError(it.inner)
	case *fusedFilterTableIterator:
		return !it.closed && !it.hasPendingRow && !it.hasPendingKeep && !it.retryableNextErr &&
			!tableIteratorHasRetryableNextError(it.inner)
	default:
		return false
	}
}

func tableIteratorHasRetryableNextError(iterator TableRowIterator) bool {
	if iterator == nil {
		return false
	}
	// Retryable state can be owned by any wrapper in a composed pipeline, not
	// only by the innermost source iterator. Inspect each wrapper's checkpoint
	// before deciding that a pre-canceled caller has no work worth preserving.
	switch it := iterator.(type) {
	case *validatingTableIterator:
		return it.tableIteratorNextErrorIsRetryable()
	case *conditionTableIterator:
		return tableIteratorHasRetryableNextError(it.inner)
	case *windowTableIterator:
		return !it.closed && (it.hasPendingRow || tableIteratorHasRetryableNextError(it.inner))
	case *filterTableIterator:
		return !it.closed && (it.hasPendingRow || it.hasPendingKeep || it.pendingCallbackArgumentCharged || it.retryableNextErr || tableIteratorHasRetryableNextError(it.inner))
	case *transformTableIterator:
		return !it.closed && (it.hasPendingRow || it.hasPendingResult || it.pendingSourceRowOwned || tableIteratorHasRetryableNextError(it.inner))
	case *projectFilterTableIterator:
		return !it.closed && (it.hasPendingRow || it.hasPendingProjected || it.hasPendingKeep || it.pendingSourceRowOwned || tableIteratorHasRetryableNextError(it.inner))
	case *filterProjectTableIterator:
		return !it.closed && (it.hasPendingRow || it.hasPendingKeep || tableIteratorHasRetryableNextError(it.inner))
	case *fusedFilterTableIterator:
		return !it.closed && (it.hasPendingRow || it.hasPendingKeep || it.pendingSourceRowOwned || it.retryableNextErr || tableIteratorHasRetryableNextError(it.inner))
	case *lastNTableIterator:
		return !it.closed && (it.hasPendingRow || it.retryableNextErr || tableIteratorHasRetryableNextError(it.inner))
	case *expandListColumnIterator:
		return !it.closed && (it.hasPendingRow || it.hasPendingItem || it.hasPendingOutput || tableIteratorHasRetryableNextError(it.inner))
	case *expandTableColumnIterator:
		return !it.closed && (it.hasPendingSourceRow || it.hasPendingNestedRow || it.nested != nil || tableIteratorHasRetryableNextError(it.outer) || tableIteratorHasRetryableNextError(it.nested))
	case *deferredTableIterator:
		return !it.closed && (it.pendingChildErr != nil || hasTableIteratorCloseAttempted(it.inner) || tableIteratorHasRetryableNextError(it.inner))
	case *transformColumnsTableIterator:
		return !it.closed && (it.hasPendingRow || it.hasPendingResult || it.pendingChildErr != nil || tableIteratorHasRetryableNextError(it.inner))
	case *groupLazyIterator:
		return !it.closed && (it.pendingChildErr != nil || it.sourcePendingRow != nil || tableIteratorHasRetryableNextError(it.sourceIterator) || tableIteratorHasRetryableNextError(it.inner))
	case *localGroupStreamingIterator:
		return !it.closed && (it.hasCandidate || it.candidateSourceRowPendingRelease || it.retainedReservation != nil || (it.candidateEquality != nil && it.candidateEquality.hasPendingCleanup()) || it.pendingChildErr != nil || tableIteratorHasRetryableNextError(it.inner))
	case *filterThenProjectDistinctTableIterator:
		return !it.closed && (it.hasPendingRow || it.hasPendingKeep || it.pendingChildErr != nil || tableIteratorHasRetryableNextError(it.inner))
	case *filterProjectDistinctTableIterator:
		return !it.closed && (it.hasPendingRow || it.hasPendingKeep || it.pendingChildErr != nil || tableIteratorHasRetryableNextError(it.inner))
	case *projectDistinctTableIterator:
		return !it.closed && (it.hasPendingRow || it.hasPendingKeep || it.hasProjected || it.pendingSourceRowOwned || it.pendingChildErr != nil || tableIteratorHasRetryableNextError(it.inner))
	case *distinctTableIterator:
		return !it.closed && (it.hasPendingRow || it.pendingChildErr != nil || tableIteratorHasRetryableNextError(it.inner))
	}
	owner, ok := iterator.(interface {
		tableIteratorNextErrorIsRetryable() bool
	})
	return ok && owner.tableIteratorNextErrorIsRetryable()
}

type ownedTableIterator interface {
	nextOwned(*EvaluationContext) (Value, bool, error)
	releasePublishedRowReservation() error
}

type tableIteratorNextBudgetObservation struct {
	iterator TableRowIterator
	context  *EvaluationContext
	before   int64
	after    int64
	owned    bool
	err      error
}

var tableIteratorNextBudgetObserver struct {
	sync.RWMutex
	fn func(tableIteratorNextBudgetObservation)
}

func setTableIteratorNextBudgetObserver(observer func(tableIteratorNextBudgetObservation)) func() {
	tableIteratorNextBudgetObserver.Lock()
	previous := tableIteratorNextBudgetObserver.fn
	tableIteratorNextBudgetObserver.fn = observer
	tableIteratorNextBudgetObserver.Unlock()
	return func() {
		tableIteratorNextBudgetObserver.Lock()
		tableIteratorNextBudgetObserver.fn = previous
		tableIteratorNextBudgetObserver.Unlock()
	}
}

func notifyTableIteratorNextBudgetObserver(observation tableIteratorNextBudgetObservation) {
	tableIteratorNextBudgetObserver.RLock()
	observer := tableIteratorNextBudgetObserver.fn
	tableIteratorNextBudgetObserver.RUnlock()
	if observer != nil {
		observer(observation)
	}
}

func invokeTableIteratorNextObserved(iterator TableRowIterator, context *EvaluationContext, owned bool, next func() (Value, bool, error)) (row Value, ok bool, err error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	before := context.BytesConsumed()
	defer func() {
		notifyTableIteratorNextBudgetObserver(tableIteratorNextBudgetObservation{
			iterator: iterator, context: context, before: before, after: context.BytesConsumed(), owned: owned, err: err,
		})
	}()
	defer func() {
		if recovered := recover(); recovered != nil {
			row = Value{}
			ok = false
			err = fmt.Errorf("table iterator Next panicked: %v", recovered)
		}
	}()
	return next()
}

func invokeTableIteratorNextOwned(iterator TableRowIterator, context *EvaluationContext) (Value, bool, error) {
	if owned, ok := iterator.(ownedTableIterator); ok {
		return invokeTableIteratorNextObserved(iterator, context, true, func() (Value, bool, error) {
			return owned.nextOwned(context)
		})
	}
	return invokeTableIteratorNext(iterator, context)
}

func releaseOwnedTableIteratorRow(iterator TableRowIterator) error {
	owner, ok := iterator.(interface{ releasePublishedRowReservation() error })
	if !ok {
		return nil
	}
	return owner.releasePublishedRowReservation()
}

// tableIteratorRequiresRetainedOutputRowReservation defaults ordinary row
// producers to retaining the normalized row. Operators that deliberately
// preserve an existing unowned row or replace only temporary working state
// implement the interface explicitly to opt out; ExpandList and ExpandTable
// use that distinction to avoid charging eager inputs twice.
func tableIteratorPreservesSparseOptionalFields(iterator TableRowIterator) bool {
	if iterator == nil {
		return false
	}
	if owner, ok := iterator.(interface{ tableIteratorPreservesSparseOptionalFields() bool }); ok {
		return owner.tableIteratorPreservesSparseOptionalFields()
	}
	_, ok := iterator.(interface{ tableRowsPreserveSparseOptionalFields() })
	return ok
}

func tableIteratorRequiresRetainedOutputRowReservation(iterator TableRowIterator) bool {
	if iterator == nil {
		return false
	}
	owner, ok := iterator.(interface {
		tableIteratorRequiresRetainedOutputRowReservation() bool
	})
	if !ok {
		return true
	}
	return owner.tableIteratorRequiresRetainedOutputRowReservation()
}

// tableIteratorPublishedRowReservationBytes reports the retained charge for
// a child row currently held by an owned parent. It is intentionally zero for
// sources that publish no row token: rebuilding an ExpandList output from an
// uncharged eager/source row must not introduce a new caller-owned charge.
func tableIteratorPublishedRowReservationBytes(iterator TableRowIterator) int64 {
	owner, ok := iterator.(interface{ publishedRowReservationBytes() int64 })
	if !ok {
		return 0
	}
	return owner.publishedRowReservationBytes()
}

// deferredTableIterator forwards row ownership operations to the iterator it
// opened. Keeping this boundary transparent lets retaining parents adopt the
// validator's published-row token instead of double-charging the same row.
func (it *deferredTableIterator) publishedRowReservationBytes() int64 {
	if it == nil || it.inner == nil {
		return 0
	}
	owner, ok := it.inner.(interface{ publishedRowReservationBytes() int64 })
	if !ok {
		return 0
	}
	return owner.publishedRowReservationBytes()
}

func (it *deferredTableIterator) tableIteratorRequiresRetainedOutputRowReservation() bool {
	if it == nil {
		return false
	}
	return tableIteratorRequiresRetainedOutputRowReservation(it.inner)
}

func (it *deferredTableIterator) adoptPublishedRowReservation(ctx *EvaluationContext, requiredBytes int64) (*retainedByteReservation, bool, error) {
	if it == nil || it.inner == nil {
		return nil, false, nil
	}
	owner, ok := it.inner.(interface {
		adoptPublishedRowReservation(*EvaluationContext, int64) (*retainedByteReservation, bool, error)
	})
	if !ok {
		return nil, false, nil
	}
	return owner.adoptPublishedRowReservation(ctx, requiredBytes)
}

// releaseTableIteratorTransientCaches drops per-iterator lookup caches after
// a parent hits a retryable budget boundary. The cursor and pending row remain
// intact; the cache is rebuilt on the next demand under that demand's context.

func releaseTableIteratorTransientCaches(iterator TableRowIterator) error {
	owner, ok := iterator.(interface{ releaseTransientCaches() error })
	if !ok {
		return nil
	}
	return owner.releaseTransientCaches()
}

// invokeTableIteratorNext contains panics raised by a source iterator and
// converts them into ordinary errors. Wrappers then apply their normal
// terminal/transient-error policy and run their existing Close path.

func invokeTableIteratorNext(iterator TableRowIterator, context *EvaluationContext) (Value, bool, error) {
	return invokeTableIteratorNextObserved(iterator, context, false, func() (Value, bool, error) {
		return iterator.Next(context)
	})
}

// invokeTableIteratorNextDeferredEOF propagates Equality's paired-EOF boundary
// through nested validating wrappers. Deferring only the outer wrapper is not
// sufficient: an inner validator would still auto-Close its child at EOF and
// could run a user Close callback before the sibling cursor is probed.

func invokeTableIteratorNextDeferredEOF(iterator TableRowIterator, context *EvaluationContext) (Value, bool, error) {
	if deferred, ok := iterator.(interface {
		nextDeferredEOF(*EvaluationContext) (Value, bool, error)
	}); ok {
		return invokeTableIteratorNextObserved(iterator, context, false, func() (Value, bool, error) {
			return deferred.nextDeferredEOF(context)
		})
	}
	return invokeTableIteratorNext(iterator, context)
}

// invokeTableIteratorClose contains cleanup panics. Callers mark ownership
// closed before invoking it, so even a panic cannot cause a second Close.

func invokeTableIteratorClose(iterator TableRowIterator) (err error) {
	if iterator == nil {
		return nil
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			err = tableIteratorClosePanicError{recovered: recovered}
		}
	}()
	return iterator.Close()
}

// tableIteratorClosePanicError marks a Close callback that panicked. The call
// already aborted, so the failure is a historical diagnostic and must not be
// replayed against the same child.

type tableIteratorClosePanicError struct{ recovered any }

func (e tableIteratorClosePanicError) Error() string {
	return fmt.Sprintf("table iterator Close panicked: %v", e.recovered)
}

func isTableIteratorClosePanic(err error) bool {
	var panicErr tableIteratorClosePanicError
	return errors.As(err, &panicErr)
}

// invokeTableIteratorFactory contains panics raised while opening a lazy source.
// A panic is surfaced as a construction error; no iterator is available to
// close unless the factory returned one normally.

func invokeTableIteratorFactory(factory TableIteratorFactory) (iterator TableRowIterator, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			iterator = nil
			err = fmt.Errorf("table iterator factory panicked: %v", recovered)
		}
	}()
	return factory()
}
