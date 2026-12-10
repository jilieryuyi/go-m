package runtime

import (
	"errors"
	"strings"
	"testing"
)

type p1980RepeatedCloseErrorIterator struct {
	closeCalls int
	closeErr error
}

func (it *p1980RepeatedCloseErrorIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p1980RepeatedCloseErrorIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

// P10-1980 verifies that repeated cleanup retries preserve the original
// diagnostic without adding another copy of the same cause to the error tree.
func TestCloseTableIteratorOnceDeduplicatesRepeatedCause(t *testing.T) {
	cause := errors.New("P10-1980 repeated child close failure")
	child := &p1980RepeatedCloseErrorIterator{closeErr: cause}
	var owner TableRowIterator = child
	var closed bool
	var diagnostic error

	for attempt := 1; attempt <= 4; attempt++ {
		err := closeTableIteratorOnce(&owner, &closed, &diagnostic)
		if !errors.Is(err, cause) {
			t.Fatalf("attempt %d error=%v, want original cause", attempt, err)
		}
		if got := strings.Count(err.Error(), cause.Error()); got != 1 {
			t.Fatalf("attempt %d diagnostic contains cause %d times, want once: %v", attempt, got, err)
		}
	}
	if child.closeCalls != 4 {
		t.Fatalf("child Close calls=%d, want 4 retry attempts", child.closeCalls)
	}
	if owner == nil {
		t.Fatal("child without cleanup-state contract should remain owned for retry")
	}
}

func TestStreamJoinCloseDeduplicatesRepeatedProbeCloseCause(t *testing.T) {
	cause := errors.New("P10-1980 repeated Join probe close failure")
	probe := &p1980RepeatedCloseErrorIterator{closeErr: cause}
	iterator := &streamJoinIterator{left: probe}

	for attempt := 1; attempt <= 4; attempt++ {
		err := iterator.Close()
		if !errors.Is(err, cause) {
			t.Fatalf("attempt %d Join.Close error=%v, want original cause", attempt, err)
		}
		if got := strings.Count(err.Error(), cause.Error()); got != 1 {
			t.Fatalf("attempt %d Join diagnostic contains cause %d times, want once: %v", attempt, got, err)
		}
	}
	if probe.closeCalls != 4 {
		t.Fatalf("probe Close calls=%d, want 4 retry attempts", probe.closeCalls)
	}
	if iterator.left != probe || !iterator.tableIteratorCleanupPending() {
		t.Fatal("Join lost the still-owned probe iterator after repeated Close failures")
	}
}
