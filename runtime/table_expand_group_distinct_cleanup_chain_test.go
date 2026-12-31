package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

type p1978CleanupChainLeaf struct {
	closeCalls int
	pending    bool
	firstErr   error
}

func (it *p1978CleanupChainLeaf) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p1978CleanupChainLeaf) Close() error {
	it.closeCalls++
	if it.closeCalls == 1 {
		return it.firstErr
	}
	it.pending = false
	return nil
}

func (it *p1978CleanupChainLeaf) tableIteratorCleanupPending() bool {
	return it.pending
}

// P10-1978 verifies transitive cleanup ownership across the actual operator
// nesting Expand -> Group -> Distinct -> source. A failed leaf Close must
// remain reachable from the root and be retried exactly once per layer.
func TestExpandGroupDistinctPropagatesAndRetriesLeafCleanup(t *testing.T) {
	leafFailure := errors.New("P10-1978 leaf cleanup still pending")
	leaf := &p1978CleanupChainLeaf{pending: true, firstErr: leafFailure}
	distinct := &distinctTableIterator{inner: leaf, seen: make(map[string]struct{})}
	group := &groupLazyIterator{inner: distinct}
	expand := &expandTableColumnIterator{outer: group}

	rootState, ok := TableRowIterator(expand).(tableIteratorCleanupState)
	if !ok {
		t.Fatal("Expand does not implement cleanup-state contract")
	}
	if !rootState.tableIteratorCleanupPending() {
		t.Fatal("root should report ownership before Close")
	}

	firstErr := expand.Close()
	if !errors.Is(firstErr, leafFailure) {
		t.Fatalf("first Expand.Close=%v, want leaf cleanup failure", firstErr)
	}
	if expand.outer != group || group.inner != distinct || distinct.inner != leaf {
		t.Fatal("first Close broke Expand -> Group -> Distinct -> source ownership chain")
	}
	if !rootState.tableIteratorCleanupPending() ||
		!group.tableIteratorCleanupPending() ||
		!distinct.tableIteratorCleanupPending() {
		t.Fatal("one or more layers failed to propagate pending leaf cleanup")
	}
	if leaf.closeCalls != 1 {
		t.Fatalf("leaf Close calls after first attempt=%d, want 1", leaf.closeCalls)
	}

	retryErr := expand.Close()
	if retryErr != nil {
		t.Fatalf("retry Expand.Close=%v, want nil after transient leaf cleanup completed", retryErr)
	}
	if leaf.closeCalls != 2 || leaf.pending {
		t.Fatalf("leaf Close calls=%d pending=%t, want 2/false", leaf.closeCalls, leaf.pending)
	}
	if expand.outer != nil || group.inner != nil || distinct.inner != nil {
		t.Fatal("completed retry retained a child ownership handle")
	}
	if rootState.tableIteratorCleanupPending() ||
		group.tableIteratorCleanupPending() ||
		distinct.tableIteratorCleanupPending() {
		t.Fatal("completed retry left transitive cleanup pending")
	}

	if err := expand.Close(); err != nil {
		t.Fatalf("third Expand.Close=%v, want nil after cleanup completed", err)
	}
	if leaf.closeCalls != 2 {
		t.Fatalf("third Close replayed leaf callback: calls=%d, want 2", leaf.closeCalls)
	}
}

// P10-1992 extends the nested cleanup chain through TransformColumns. Every
// wrapper must retain the next layer until the leaf has actually completed.
func TestTransformExpandGroupDistinctPropagatesLeafCleanup(t *testing.T) {
	leafFailure := errors.New("P10-1992 nested leaf cleanup failure")
	leaf := &p1978CleanupChainLeaf{pending: true, firstErr: leafFailure}
	distinct := &distinctTableIterator{inner: leaf, seen: make(map[string]struct{})}
	group := &groupLazyIterator{inner: distinct}
	expand := &expandTableColumnIterator{outer: group}
	transform := &transformColumnsTableIterator{inner: expand}

	firstErr := transform.Close()
	if !errors.Is(firstErr, leafFailure) {
		t.Fatalf("first TransformColumns.Close=%v, want leaf failure", firstErr)
	}
	if transform.inner != expand || expand.outer != group || group.inner != distinct || distinct.inner != leaf {
		t.Fatal("first Close broke TransformColumns -> Expand -> Group -> Distinct -> source ownership")
	}
	if !transform.tableIteratorCleanupPending() || !expand.tableIteratorCleanupPending() ||
		!group.tableIteratorCleanupPending() || !distinct.tableIteratorCleanupPending() {
		t.Fatal("pending cleanup was not propagated through every wrapper")
	}

	retryErr := transform.Close()
	if retryErr != nil {
		t.Fatalf("retry TransformColumns.Close=%v, want nil after transient leaf cleanup completed", retryErr)
	}
	if leaf.closeCalls != 2 || leaf.pending {
		t.Fatalf("leaf Close calls=%d pending=%t, want 2/false", leaf.closeCalls, leaf.pending)
	}
	if transform.inner != nil || expand.outer != nil || group.inner != nil || distinct.inner != nil {
		t.Fatal("completed nested cleanup retained a child handle")
	}
	if transform.tableIteratorCleanupPending() || expand.tableIteratorCleanupPending() ||
		group.tableIteratorCleanupPending() || distinct.tableIteratorCleanupPending() {
		t.Fatal("completed cleanup remains pending in a wrapper")
	}
	if err := transform.Close(); err != nil {
		t.Fatalf("idempotent Close=%v, want nil after cleanup completed", err)
	}
	if leaf.closeCalls != 2 {
		t.Fatalf("idempotent Close replayed leaf callback: calls=%d", leaf.closeCalls)
	}
}

// P10-1993 combines a retryable root working-set refund with a transitive
// Expand -> Group -> Distinct -> source Close failure. Repairing one owner
// must not hide or detach the other cleanup obligation.
func TestTransformExpandGroupDistinctRetriesIndependentRootAndLeafOwners(t *testing.T) {
	rootContext := NewEvaluationContextWithLimits(nil, 10, 1024)
	rootWorkingSet := injectWorkingSetReleaseFailure(t, rootContext)
	leafFailure := errors.New("P10-1993 transitive leaf cleanup failure")
	leaf := &p1978CleanupChainLeaf{pending: true, firstErr: leafFailure}
	distinct := &distinctTableIterator{inner: leaf, seen: make(map[string]struct{})}
	group := &groupLazyIterator{inner: distinct}
	expand := &expandTableColumnIterator{outer: group}
	transform := &transformColumnsTableIterator{
		inner:      expand,
		workingSet: rootWorkingSet,
	}

	firstErr := transform.Close()
	if firstErr == nil || !errors.Is(firstErr, leafFailure) ||
		!strings.Contains(firstErr.Error(), "working set close cleanup") {
		t.Fatalf("first Close=%v, want independent root refund and leaf errors", firstErr)
	}
	if transform.workingSet != rootWorkingSet || transform.inner != expand ||
		expand.outer != group || group.inner != distinct || distinct.inner != leaf {
		t.Fatal("first Close detached an owner whose cleanup is still pending")
	}
	if !transform.tableIteratorCleanupPending() || !expand.tableIteratorCleanupPending() ||
		!group.tableIteratorCleanupPending() || !distinct.tableIteratorCleanupPending() {
		t.Fatal("pending cleanup was not visible from the root")
	}
	if leaf.closeCalls != 1 {
		t.Fatalf("leaf Close calls after first attempt=%d, want 1", leaf.closeCalls)
	}

	repairWorkingSetReleaseFailure(t, rootContext)
	retryErr := transform.Close()
	if retryErr != nil {
		t.Fatalf("retry Close=%v, want nil after root refund and leaf cleanup completed", retryErr)
	}
	if transform.workingSet != nil || transform.inner != nil ||
		expand.outer != nil || group.inner != nil || distinct.inner != nil {
		t.Fatal("successful retry retained a root or nested child handle")
	}
	if transform.tableIteratorCleanupPending() || expand.tableIteratorCleanupPending() ||
		group.tableIteratorCleanupPending() || distinct.tableIteratorCleanupPending() {
		t.Fatal("successful retry left transitive cleanup pending")
	}
	if leaf.closeCalls != 2 || leaf.pending {
		t.Fatalf("leaf Close calls=%d pending=%t, want 2/false", leaf.closeCalls, leaf.pending)
	}
	if got := rootContext.BytesConsumed(); got != 0 {
		t.Fatalf("root context bytes after retry=%d, want 0", got)
	}
}

// P10-1997 combines independent working-set refund failures at the
// TransformColumns and ExpandTableColumn layers with a retryable leaf Close.
// Repairing the two ledgers must not detach the nested iterator owner.
func TestTransformExpandGroupDistinctRetriesAllIndependentCleanupOwners(t *testing.T) {
	rootContext := NewEvaluationContextWithLimits(nil, 10, 1024)
	expandContext := NewEvaluationContextWithLimits(nil, 10, 1024)
	rootWorkingSet := injectWorkingSetReleaseFailure(t, rootContext)
	expandWorkingSet := injectWorkingSetReleaseFailure(t, expandContext)
	leafFailure := errors.New("P10-1997 deepest source cleanup failure")

	leaf := &p1978CleanupChainLeaf{pending: true, firstErr: leafFailure}
	distinct := &distinctTableIterator{inner: leaf, seen: make(map[string]struct{})}
	group := &groupLazyIterator{inner: distinct}
	expand := &expandTableColumnIterator{
		outer:      group,
		workingSet: expandWorkingSet,
	}
	transform := &transformColumnsTableIterator{
		inner:      expand,
		workingSet: rootWorkingSet,
	}

	firstErr := transform.Close()
	if firstErr == nil || !errors.Is(firstErr, leafFailure) ||
		!strings.Contains(firstErr.Error(), "working set close cleanup") {
		t.Fatalf("first Close=%v, want root/Expand refund errors and leaf Close error", firstErr)
	}
	if transform.workingSet != rootWorkingSet || transform.inner != expand ||
		expand.workingSet != expandWorkingSet || expand.outer != group ||
		group.inner != distinct || distinct.inner != leaf {
		t.Fatal("first Close detached one or more independently pending cleanup owners")
	}
	if !transform.tableIteratorCleanupPending() || !expand.tableIteratorCleanupPending() ||
		!group.tableIteratorCleanupPending() || !distinct.tableIteratorCleanupPending() {
		t.Fatal("pending cleanup ownership is not visible through the full pipeline")
	}
	if leaf.closeCalls != 1 {
		t.Fatalf("leaf Close calls after first attempt=%d, want 1", leaf.closeCalls)
	}

	// Repair both independent aggregate ledgers. The original reservation
	// tokens remain owned by their respective wrappers and must refund once.
	repairWorkingSetReleaseFailure(t, rootContext)
	repairWorkingSetReleaseFailure(t, expandContext)
	secondErr := transform.Close()
	if secondErr != nil {
		t.Fatalf("second Close=%v, want nil after refunds and leaf cleanup completed", secondErr)
	}
	if transform.workingSet != nil || transform.inner != nil ||
		expand.workingSet != nil || expand.outer != nil ||
		group.inner != nil || distinct.inner != nil {
		t.Fatal("successful retry retained a root, intermediate, or leaf owner")
	}
	if transform.tableIteratorCleanupPending() || expand.tableIteratorCleanupPending() ||
		group.tableIteratorCleanupPending() || distinct.tableIteratorCleanupPending() {
		t.Fatal("successful retry left cleanup pending in a pipeline layer")
	}
	if leaf.closeCalls != 2 || leaf.pending {
		t.Fatalf("leaf Close calls=%d pending=%t, want 2/false", leaf.closeCalls, leaf.pending)
	}
	if got := rootContext.BytesConsumed(); got != 0 {
		t.Fatalf("root context bytes after retry=%d, want 0", got)
	}
	if got := expandContext.BytesConsumed(); got != 0 {
		t.Fatalf("Expand context bytes after retry=%d, want 0", got)
	}

	if err := transform.Close(); err != nil {
		t.Fatalf("terminal Close=%v, want nil after cleanup completed", err)
	}
	if leaf.closeCalls != 2 {
		t.Fatalf("terminal Close replayed leaf callback: calls=%d", leaf.closeCalls)
	}
}

// P10-1998 repairs nested cleanup owners in separate phases. A successful
// root refund must not hide the still-failing Expand refund; once the leaf
// iterator has completed, Expand must remain attached solely for its own
// outstanding working-set reservation.
func TestTransformExpandGroupDistinctRecoversCleanupOwnersInSeparatePhases(t *testing.T) {
	rootContext := NewEvaluationContextWithLimits(nil, 10, 1024)
	expandContext := NewEvaluationContextWithLimits(nil, 10, 1024)
	rootWorkingSet := injectWorkingSetReleaseFailure(t, rootContext)
	expandWorkingSet := injectWorkingSetReleaseFailure(t, expandContext)
	leafFailure := errors.New("P10-1998 staged leaf cleanup failure")

	leaf := &p1978CleanupChainLeaf{pending: true, firstErr: leafFailure}
	distinct := &distinctTableIterator{inner: leaf, seen: make(map[string]struct{})}
	group := &groupLazyIterator{inner: distinct}
	expand := &expandTableColumnIterator{outer: group, workingSet: expandWorkingSet}
	transform := &transformColumnsTableIterator{inner: expand, workingSet: rootWorkingSet}

	firstErr := transform.Close()
	if firstErr == nil || !errors.Is(firstErr, leafFailure) ||
		!strings.Contains(firstErr.Error(), "working set close cleanup") {
		t.Fatalf("first Close=%v, want both refund and leaf failures", firstErr)
	}
	if transform.workingSet != rootWorkingSet || expand.workingSet != expandWorkingSet ||
		transform.inner != expand || expand.outer != group {
		t.Fatal("first Close did not retain all failed owners")
	}
	if leaf.closeCalls != 1 || !leaf.pending {
		t.Fatalf("leaf after first Close: calls=%d pending=%t, want 1/true", leaf.closeCalls, leaf.pending)
	}

	// Recover only the root reservation. The intermediate refund is still
	// broken, but its child chain is independently allowed to finish cleanup.
	repairWorkingSetReleaseFailure(t, rootContext)
	secondErr := transform.Close()
	if secondErr == nil || errors.Is(secondErr, leafFailure) ||
		!strings.Contains(secondErr.Error(), "working set close cleanup") {
		t.Fatalf("second Close=%v, want only the still-broken Expand refund", secondErr)
	}
	if transform.workingSet != nil || transform.inner != expand {
		t.Fatal("root did not release its own reservation or detached pending Expand")
	}
	if expand.workingSet != expandWorkingSet || expand.outer != nil {
		t.Fatal("Expand must retain only its failed reservation after child cleanup completes")
	}
	if !transform.tableIteratorCleanupPending() || !expand.tableIteratorCleanupPending() {
		t.Fatal("root stopped reporting pending cleanup while Expand refund remains outstanding")
	}
	if leaf.closeCalls != 2 || leaf.pending {
		t.Fatalf("leaf after second Close: calls=%d pending=%t, want 2/false", leaf.closeCalls, leaf.pending)
	}

	// Now recover only the intermediate reservation. Root retry must reach
	// that exact owner without replaying the already completed leaf callback.
	repairWorkingSetReleaseFailure(t, expandContext)
	thirdErr := transform.Close()
	if thirdErr != nil {
		t.Fatalf("third Close=%v, want nil after all refunds and leaf cleanup completed", thirdErr)
	}
	if transform.workingSet != nil || transform.inner != nil ||
		expand.workingSet != nil || expand.outer != nil {
		t.Fatal("final staged retry retained a completed owner")
	}
	if transform.tableIteratorCleanupPending() || expand.tableIteratorCleanupPending() {
		t.Fatal("final staged retry still reports pending cleanup")
	}
	if leaf.closeCalls != 2 {
		t.Fatalf("final retry replayed completed leaf Close: calls=%d, want 2", leaf.closeCalls)
	}
	if got := rootContext.BytesConsumed(); got != 0 {
		t.Fatalf("root context bytes=%d, want 0", got)
	}
	if got := expandContext.BytesConsumed(); got != 0 {
		t.Fatalf("Expand context bytes=%d, want 0", got)
	}
}

// P10-1999 adds a third independent reservation owner and recovers them in
// non-adjacent phases. The outer TransformColumns failure must not prevent
// the middle TransformColumns and Expand layers from making cleanup progress.
func TestNestedTransformExpandCleanupRecoversThreeOwnersOutOfOrder(t *testing.T) {
	outerContext := NewEvaluationContextWithLimits(nil, 10, 1024)
	middleContext := NewEvaluationContextWithLimits(nil, 10, 1024)
	expandContext := NewEvaluationContextWithLimits(nil, 10, 1024)
	outerWorkingSet := injectWorkingSetReleaseFailure(t, outerContext)
	middleWorkingSet := injectWorkingSetReleaseFailure(t, middleContext)
	expandWorkingSet := injectWorkingSetReleaseFailure(t, expandContext)
	leafFailure := errors.New("P10-1999 leaf cleanup failure")

	leaf := &p1978CleanupChainLeaf{pending: true, firstErr: leafFailure}
	distinct := &distinctTableIterator{inner: leaf, seen: make(map[string]struct{})}
	group := &groupLazyIterator{inner: distinct}
	expand := &expandTableColumnIterator{outer: group, workingSet: expandWorkingSet}
	middle := &transformColumnsTableIterator{inner: expand, workingSet: middleWorkingSet}
	outer := &transformColumnsTableIterator{inner: middle, workingSet: outerWorkingSet}

	firstErr := outer.Close()
	if firstErr == nil || !errors.Is(firstErr, leafFailure) ||
		!strings.Contains(firstErr.Error(), "working set close cleanup") {
		t.Fatalf("first Close=%v, want three refund failures and leaf failure", firstErr)
	}
	if outer.workingSet != outerWorkingSet || middle.workingSet != middleWorkingSet ||
		expand.workingSet != expandWorkingSet || outer.inner != middle ||
		middle.inner != expand || expand.outer != group {
		t.Fatal("first Close detached one or more of the three pending owners")
	}
	if leaf.closeCalls != 1 || !leaf.pending {
		t.Fatalf("leaf first Close calls=%d pending=%t, want 1/true", leaf.closeCalls, leaf.pending)
	}

	// Repair the middle owner first while the root and Expand owners remain
	// broken. Close must still traverse all layers and retain the other two.
	repairWorkingSetReleaseFailure(t, middleContext)
	secondErr := outer.Close()
	if secondErr == nil || errors.Is(secondErr, leafFailure) {
		t.Fatalf("second Close=%v, want only the two unresolved refunds", secondErr)
	}
	// Both unresolved owners remain retained. Their working-set diagnostics
	// share the same cleanup sentinel and reservation-refund leaf cause, so the
	// iterator dedup contract reports that equivalent cause once while both
	// owners stay attached for later retries.
	if strings.Count(secondErr.Error(), "working set close cleanup") != 1 ||
		!errors.Is(secondErr, ErrTableWorkingSetCleanup) {
		t.Fatalf("second Close should report the shared unresolved refund cause once: %v", secondErr)
	}
	if outer.workingSet != outerWorkingSet || outer.inner != middle ||
		middle.workingSet != nil || middle.inner != expand ||
		expand.workingSet != expandWorkingSet {
		t.Fatal("middle-only recovery detached an unresolved outer or Expand owner")
	}
	if leaf.closeCalls != 2 || leaf.pending {
		t.Fatalf("leaf after middle recovery calls=%d pending=%t, want 2/false", leaf.closeCalls, leaf.pending)
	}

	// Repair the root next. Expand is still pending, but its child chain is
	// already complete and must not be closed again.
	repairWorkingSetReleaseFailure(t, outerContext)
	thirdErr := outer.Close()
	if thirdErr == nil || errors.Is(thirdErr, leafFailure) {
		t.Fatalf("third Close=%v, want only the remaining Expand refund", thirdErr)
	}
	if outer.workingSet != nil || outer.inner != middle ||
		middle.workingSet != nil || middle.inner != expand ||
		expand.workingSet != expandWorkingSet || expand.outer != nil {
		t.Fatal("root recovery lost the sole remaining Expand reservation owner")
	}
	if strings.Count(thirdErr.Error(), "working set close cleanup") != 1 {
		t.Fatalf("third Close should report only the Expand refund: %v", thirdErr)
	}
	if leaf.closeCalls != 2 {
		t.Fatalf("third Close replayed completed leaf cleanup: calls=%d", leaf.closeCalls)
	}

	// The final independent repair must release the Expand reservation and
	// let both TransformColumns wrappers detach it.
	repairWorkingSetReleaseFailure(t, expandContext)
	fourthErr := outer.Close()
	if fourthErr != nil {
		t.Fatalf("fourth Close=%v, want nil after all cleanup owners completed", fourthErr)
	}
	if outer.workingSet != nil || outer.inner != nil ||
		middle.workingSet != nil || middle.inner != nil ||
		expand.workingSet != nil || expand.outer != nil {
		t.Fatal("final recovery retained a completed cleanup owner")
	}
	if leaf.closeCalls != 2 {
		t.Fatalf("final recovery replayed leaf Close: calls=%d", leaf.closeCalls)
	}
	for name, ctx := range map[string]*EvaluationContext{
		"outer": outerContext, "middle": middleContext, "expand": expandContext,
	} {
		if got := ctx.BytesConsumed(); got != 0 {
			t.Fatalf("%s context bytes=%d, want 0", name, got)
		}
	}
}

// P10-2022 covers the same ownership chain when cleanup is triggered by
// source EOF rather than an explicit root Close. A retryable leaf failure
// must cross Distinct, Group, and Expand without losing the leaf handle.
func TestExpandGroupDistinctPropagatesAndRetriesLeafCleanupAtEOF(t *testing.T) {
	leafFailure := errors.New("P10-2022 EOF leaf cleanup pending")
	leaf := &p1978CleanupChainLeaf{pending: true, firstErr: leafFailure}
	distinct := &distinctTableIterator{inner: leaf, seen: make(map[string]struct{})}
	group := &groupLazyIterator{inner: distinct, initialized: true}
	expand := &expandTableColumnIterator{outer: group}

	_, ok, nextErr := expand.Next(NewEvaluationContext())
	if ok {
		t.Fatal("Next returned a row, want EOF")
	}
	if !errors.Is(nextErr, leafFailure) {
		t.Fatalf("EOF Next error=%v, want leaf cleanup failure", nextErr)
	}
	if leaf.closeCalls != 2 || leaf.pending {
		t.Fatalf("EOF cleanup leaf Close calls=%d pending=%t, want 2/false", leaf.closeCalls, leaf.pending)
	}
	if expand.tableIteratorCleanupPending() || group.tableIteratorCleanupPending() ||
		distinct.tableIteratorCleanupPending() {
		t.Fatal("EOF cleanup left a transitive ownership handle pending")
	}
	if expand.outer != nil || group.inner != nil || distinct.inner != nil {
		t.Fatal("EOF cleanup retained a completed child ownership handle")
	}

	// The transient leaf diagnostic clears once cleanup completes, while the
	// completed leaf callback must not be replayed by later EOF or Close calls.
	_, ok, retryErr := expand.Next(NewEvaluationContext())
	if ok || retryErr != nil {
		t.Fatalf("Next after EOF=(ok=%t, err=%v), want clean EOF", ok, retryErr)
	}
	if err := expand.Close(); err != nil {
		t.Fatalf("Close after EOF=%v, want nil after cleanup completed", err)
	}
	if leaf.closeCalls != 2 {
		t.Fatalf("post-EOF calls replayed leaf Close: calls=%d, want 2", leaf.closeCalls)
	}
}

type p1978PanickingCleanupProbe struct {
	closeCalls    int
	pending       bool
	probePanicked bool
}

func (it *p1978PanickingCleanupProbe) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p1978PanickingCleanupProbe) Close() error {
	it.closeCalls++
	if it.closeCalls == 1 {
		return errors.New("child close failed before cleanup completed")
	}
	it.pending = false
	return nil
}

func (it *p1978PanickingCleanupProbe) tableIteratorCleanupPending() bool {
	// The first post-Close ownership probe is deliberately unreliable. A
	// later probe recovers so the next explicit Close can verify completion.
	if it.closeCalls > 0 && !it.probePanicked {
		it.probePanicked = true
		panic("cleanup probe panic")
	}
	return it.pending
}

// P10-2273: Expand wrappers must conservatively retain children when their
// optional cleanup-state probe panics, then allow a later Close to retry.
func TestExpandWrappersRetainChildrenWhenCleanupProbePanics(t *testing.T) {
	t.Run("ExpandTableColumn", func(t *testing.T) {
		child := &p1978PanickingCleanupProbe{pending: true}
		iterator := &expandTableColumnIterator{outer: child}
		firstErr := iterator.Close()
		if firstErr == nil || !strings.Contains(firstErr.Error(), "cleanup-state query panicked") {
			t.Fatalf("first Close=%v, want contained cleanup probe panic", firstErr)
		}
		if iterator.outer != child || !iterator.tableIteratorCleanupPending() {
			t.Fatal("ExpandTableColumn detached child after cleanup probe panic")
		}
		if child.closeCalls != 1 {
			t.Fatalf("child Close calls=%d, want 1", child.closeCalls)
		}
		if err := iterator.Close(); err != nil {
			t.Fatalf("Close retry=%v, want successful cleanup", err)
		}
		if iterator.outer != nil || iterator.tableIteratorCleanupPending() || child.closeCalls != 2 {
			t.Fatal("ExpandTableColumn did not release child after retry")
		}
	})

	t.Run("ExpandListColumn", func(t *testing.T) {
		child := &p1978PanickingCleanupProbe{pending: true}
		iterator := &expandListColumnIterator{inner: child}
		firstErr := iterator.Close()
		if firstErr == nil || !strings.Contains(firstErr.Error(), "cleanup-state query panicked") {
			t.Fatalf("first Close=%v, want contained cleanup probe panic", firstErr)
		}
		if iterator.inner != child || !iterator.tableIteratorCleanupPending() {
			t.Fatal("ExpandListColumn detached child after cleanup probe panic")
		}
		if child.closeCalls != 1 {
			t.Fatalf("child Close calls=%d, want 1", child.closeCalls)
		}
		if err := iterator.Close(); err != nil {
			t.Fatalf("Close retry=%v, want successful cleanup", err)
		}
		if iterator.inner != nil || iterator.tableIteratorCleanupPending() || child.closeCalls != 2 {
			t.Fatal("ExpandListColumn did not release child after retry")
		}
	})
}

// P10-2274 covers the ExpandList shape of the transitive
// Expand -> Group -> Distinct -> source cleanup chain. A cancelled caller
// must still observe the pending leaf diagnostic, and a later Close retries
// the leaf without losing any intermediate ownership handle.
func TestExpandListGroupDistinctPropagatesPendingCleanupAcrossCancellation(t *testing.T) {
	leafFailure := errors.New("ExpandList nested Group-Distinct cleanup pending")
	leaf := &p1978CleanupChainLeaf{pending: true, firstErr: leafFailure}
	distinct := &distinctTableIterator{inner: leaf, seen: make(map[string]struct{})}
	group := &groupLazyIterator{inner: distinct}
	expand := &expandListColumnIterator{inner: group}

	firstErr := expand.Close()
	if !errors.Is(firstErr, leafFailure) {
		t.Fatalf("first ExpandList.Close=%v, want leaf cleanup failure", firstErr)
	}
	if expand.inner != group || group.inner != distinct || distinct.inner != leaf {
		t.Fatal("first Close broke ExpandList -> Group -> Distinct -> source ownership")
	}
	if !expand.tableIteratorCleanupPending() || !group.tableIteratorCleanupPending() ||
		!distinct.tableIteratorCleanupPending() {
		t.Fatal("pending cleanup was not propagated through the ExpandList chain")
	}
	if leaf.closeCalls != 1 {
		t.Fatalf("leaf Close calls after first attempt=%d, want 1", leaf.closeCalls)
	}

	host, cancel := context.WithCancel(context.Background())
	cancel()
	_, ok, nextErr := expand.Next(NewEvaluationContextWithContext(host))
	if ok || !errors.Is(nextErr, leafFailure) || errors.Is(nextErr, context.Canceled) {
		t.Fatalf("closed ExpandList.Next=(%t,%v), want pending leaf diagnostic before cancellation", ok, nextErr)
	}
	_, ok, repeatedErr := expand.Next(NewEvaluationContext())
	if ok || repeatedErr != nextErr {
		t.Fatalf("repeated closed Next=(%t,%v), want stable diagnostic %v", ok, repeatedErr, nextErr)
	}
	if leaf.closeCalls != 1 {
		t.Fatalf("closed Next retried child Close: calls=%d, want 1", leaf.closeCalls)
	}

	if err := expand.Close(); err != nil {
		t.Fatalf("ExpandList.Close retry=%v, want successful cleanup", err)
	}
	if expand.inner != nil || group.inner != nil || distinct.inner != nil {
		t.Fatal("successful retry retained an intermediate or leaf owner")
	}
	if expand.tableIteratorCleanupPending() || group.tableIteratorCleanupPending() ||
		distinct.tableIteratorCleanupPending() {
		t.Fatal("successful retry left transitive cleanup pending")
	}
	if leaf.closeCalls != 2 || leaf.pending {
		t.Fatalf("leaf after retry calls=%d pending=%t, want 2/false", leaf.closeCalls, leaf.pending)
	}
	if err := expand.Close(); err != nil {
		t.Fatalf("terminal ExpandList.Close=%v, want idempotent success", err)
	}
	if leaf.closeCalls != 2 {
		t.Fatalf("terminal Close replayed completed leaf callback: calls=%d", leaf.closeCalls)
	}
}

// p2322MultiRetryCleanupLeaf requires multiple independent Close retries before
// its cleanup obligation is complete.
type p2322MultiRetryCleanupLeaf struct {
	closeCalls        int
	failuresRemaining int
	pending           bool
}

func (it *p2322MultiRetryCleanupLeaf) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p2322MultiRetryCleanupLeaf) Close() error {
	it.closeCalls++
	if it.failuresRemaining > 0 {
		it.failuresRemaining--
		it.pending = true
		return fmt.Errorf("P10-2322 leaf cleanup still pending (attempt %d)", it.closeCalls)
	}
	it.pending = false
	return nil
}

func (it *p2322MultiRetryCleanupLeaf) tableIteratorCleanupPending() bool {
	return it.pending
}

// P10-2322 verifies that an ExpandList -> Group -> Distinct chain retains
// ownership across more than one failed cleanup attempt, rather than treating
// the first retry as proof that the leaf has completed.
func TestExpandListGroupDistinctRetainsOwnershipAcrossRepeatedLeafFailures(t *testing.T) {
	leaf := &p2322MultiRetryCleanupLeaf{failuresRemaining: 2}
	distinct := &distinctTableIterator{inner: leaf, seen: make(map[string]struct{})}
	group := &groupLazyIterator{inner: distinct}
	expand := &expandListColumnIterator{inner: group}

	for attempt := 1; attempt <= 2; attempt++ {
		err := expand.Close()
		if err == nil || !strings.Contains(err.Error(), "P10-2322 leaf cleanup still pending") {
			t.Fatalf("Close attempt %d=%v, want retryable leaf failure", attempt, err)
		}
		if expand.inner != group || group.inner != distinct || distinct.inner != leaf {
			t.Fatalf("attempt %d detached a still-owned child in ExpandList -> Group -> Distinct", attempt)
		}
		if !expand.tableIteratorCleanupPending() || !group.tableIteratorCleanupPending() ||
			!distinct.tableIteratorCleanupPending() {
			t.Fatalf("attempt %d did not propagate pending cleanup through every wrapper", attempt)
		}
		if leaf.closeCalls != attempt {
			t.Fatalf("attempt %d leaf Close calls=%d, want %d", attempt, leaf.closeCalls, attempt)
		}
	}

	if err := expand.Close(); err != nil {
		t.Fatalf("third Close=%v, want completion after two transient failures", err)
	}
	if expand.inner != nil || group.inner != nil || distinct.inner != nil {
		t.Fatal("successful third attempt retained a completed child handle")
	}
	if expand.tableIteratorCleanupPending() || group.tableIteratorCleanupPending() ||
		distinct.tableIteratorCleanupPending() {
		t.Fatal("successful third attempt left cleanup pending in a wrapper")
	}
	if leaf.closeCalls != 3 {
		t.Fatalf("leaf Close calls after completion=%d, want 3", leaf.closeCalls)
	}
	if err := expand.Close(); err != nil {
		t.Fatalf("repeated Close=%v, want idempotent success", err)
	}
	if leaf.closeCalls != 3 {
		t.Fatalf("repeated Close replayed leaf callback: calls=%d, want 3", leaf.closeCalls)
	}
}
