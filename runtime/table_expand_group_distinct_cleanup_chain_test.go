package runtime

import (
	"errors"
	"testing"
)

type p1978CleanupChainLeaf struct {
	closeCalls int
	pending bool
	firstErr error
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
	if !errors.Is(retryErr, leafFailure) {
		t.Fatalf("retry Expand.Close=%v, want preserved historical leaf diagnostic", retryErr)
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

	if err := expand.Close(); !errors.Is(err, leafFailure) {
		t.Fatalf("third Expand.Close=%v, want stable historical diagnostic", err)
	}
	if leaf.closeCalls != 2 {
		t.Fatalf("third Close replayed leaf callback: calls=%d, want 2", leaf.closeCalls)
	}
}
