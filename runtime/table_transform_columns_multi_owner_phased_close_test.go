package runtime

import (
	"errors"
	"strings"
	"testing"
)

type p2010PhasedCloseChild struct {
	calls int
	pending bool
	failuresRemaining int
	firstErr error
}

func (it *p2010PhasedCloseChild) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p2010PhasedCloseChild) Close() error {
	it.calls++
	if it.failuresRemaining > 0 {
		it.failuresRemaining--
		return it.firstErr
	}
	it.pending = false
	return nil
}

func (it *p2010PhasedCloseChild) tableIteratorCleanupPending() bool {
	return it.pending
}

// P10-2010 verifies that TransformColumns can recover its local working-set
// refund independently from a still-pending child cleanup.
func TestTransformColumnsCloseRecoversIndependentOwnersInPhases(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 10, 1024)
	workingSet := injectWorkingSetReleaseFailure(t, ctx)
	childFailure := errors.New("P10-2010 child cleanup remains pending")
	child := &p2010PhasedCloseChild{pending: true, failuresRemaining: 2, firstErr: childFailure}
	iterator := &transformColumnsTableIterator{
		inner: child,
		workingSet: workingSet,
	}

	firstErr := iterator.Close()
	if firstErr == nil || !errors.Is(firstErr, childFailure) ||
		!strings.Contains(firstErr.Error(), "working set close cleanup") {
		t.Fatalf("first Close=%v, want independent working-set and child failures", firstErr)
	}
	if iterator.workingSet != workingSet || iterator.inner != child ||
		!iterator.tableIteratorCleanupPending() {
		t.Fatal("first Close lost one of the independently pending owners")
	}
	if child.calls != 1 {
		t.Fatalf("child Close calls after first attempt=%d, want 1", child.calls)
	}

	// Repair only the local working-set ledger. The next Close must release
	// that owner but keep the still-pending child attached for another retry.
	repairWorkingSetReleaseFailure(t, ctx)
	secondErr := iterator.Close()
	if !errors.Is(secondErr, childFailure) {
		t.Fatalf("second Close=%v, want remaining child cleanup error", secondErr)
	}
	if iterator.workingSet != nil || iterator.inner != child ||
		!iterator.tableIteratorCleanupPending() {
		t.Fatal("partial recovery did not release only the completed working set")
	}
	if strings.Contains(secondErr.Error(), "working set close cleanup") {
		t.Fatalf("recovered working-set diagnostic remains stale: %v", secondErr)
	}
	if child.calls != 2 || !child.pending {
		t.Fatalf("child calls=%d pending=%t after second attempt, want 2/true", child.calls, child.pending)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("third Close after child recovery: %v", err)
	}
	if iterator.inner != nil || iterator.workingSet != nil ||
		iterator.tableIteratorCleanupPending() {
		t.Fatal("completed phased cleanup retained an owner")
	}
	if child.calls != 3 || child.pending {
		t.Fatalf("child calls=%d pending=%t after final attempt, want 3/false", child.calls, false)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("context bytes after cleanup=%d, want 0", got)
	}
}
