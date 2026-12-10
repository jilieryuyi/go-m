package runtime

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

type p2024ExpandListCleanupSource struct {
	calls int
	failures int
	cause error
}

func (it *p2024ExpandListCleanupSource) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, it.cause
}

func (it *p2024ExpandListCleanupSource) Close() error {
	it.calls++
	if it.calls <= it.failures {
		return fmt.Errorf("source cleanup attempt %d: %w", it.calls, it.cause)
	}
	return nil
}

func (it *p2024ExpandListCleanupSource) tableIteratorCleanupPending() bool {
	return it.calls <= it.failures
}

// P10-2024 verifies that a child Next error caused by its own EOF cleanup
// remains a cleanup obligation when it crosses ExpandListColumn.
func TestExpandListColumnKeepsChildEOFCleanupOutOfTerminalError(t *testing.T) {
	cause := errors.New("P10-2024 child EOF cleanup failure")
	source := &p2024ExpandListCleanupSource{failures: 2, cause: cause}
	distinct := &distinctTableIterator{inner: source, seen: make(map[string]struct{})}
	group := &groupLazyIterator{inner: distinct}
	expand := &expandListColumnIterator{inner: group}

	_, ok, firstErr := expand.Next(NewEvaluationContext())
	if ok || !errors.Is(firstErr, cause) {
		t.Fatalf("first Next=(ok=%t, err=%v), want child cleanup failure", ok, firstErr)
	}
	if got := strings.Count(firstErr.Error(), cause.Error()); got != 1 {
		t.Fatalf("first Next repeats cleanup diagnostic %d times: %v", got, firstErr)
	}
	if expand.terminalErr != nil {
		t.Fatalf("terminalErr=%v, want nil for cleanup-only child failure", expand.terminalErr)
	}
	if expand.inner != group || !expand.tableIteratorCleanupPending() {
		t.Fatal("ExpandList detached child while cleanup remained pending")
	}
	if source.calls != 2 {
		t.Fatalf("source Close calls=%d, want initial attempt plus cleanup retry", source.calls)
	}

	if err := expand.Close(); err != nil {
		t.Fatalf("Close retry=%v, want successful cleanup", err)
	}
	if source.calls != 3 {
		t.Fatalf("source Close calls after retry=%d, want 3", source.calls)
	}
	if expand.inner != nil || group.inner != nil || distinct.inner != nil {
		t.Fatal("successful cleanup retained a nested owner")
	}
	if expand.tableIteratorCleanupPending() || group.tableIteratorCleanupPending() ||
		distinct.tableIteratorCleanupPending() {
		t.Fatal("successful cleanup left transitive ownership pending")
	}
	if expand.terminalErr != nil {
		t.Fatalf("terminalErr after cleanup retry=%v, want nil", expand.terminalErr)
	}
}
