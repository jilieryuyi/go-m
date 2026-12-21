package runtime

import (
	"errors"
	"strings"
	"testing"
)

type materializationRefundInterferenceIterator struct {
	context *EvaluationContext
	closeCalls int
}

func (it *materializationRefundInterferenceIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *materializationRefundInterferenceIterator) Close() error {
	it.closeCalls++
	// Simulate an unrelated/stale refund racing the materializer's owned
	// reservation. The iterator contract permits arbitrary cleanup behavior;
	// this deliberately creates an aggregate/token mismatch for regression.
	it.context.releaseBytes(64)
	// The rollback under test only runs for a failed materialization, so the
	// cleanup interference has to surface as a cleanup failure.
	return errors.New("synthetic materialization source close failure")
}

// The interference already happened; this double has nothing left to retry, so
// the diagnostic must not keep the wrapper holding ownership of it.
func (*materializationRefundInterferenceIterator) tableIteratorCleanupPending() bool { return false }

func TestMaterializePreservesReservationWhenRollbackRefundFails(t *testing.T) {
	context := NewEvaluationContextWithLimits(nil, 10, 256)
	var source *materializationRefundInterferenceIterator
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		source = &materializationRefundInterferenceIterator{context: context}
		return source, nil
	})
	if err != nil {
		t.Fatalf("NewLazyTable: %v", err)
	}

	result, reservation, err := table.materializeWithReservation(context, 0)
	if result != nil {
		t.Fatal("failed materialization returned a snapshot")
	}
	if err == nil || !strings.Contains(err.Error(), "reservation release") {
		t.Fatalf("materialization error = %v, want surfaced reservation refund failure", err)
	}
	if reservation == nil {
		t.Fatal("failed refund discarded the live reservation token")
	}
	if got := reservation.Bytes(); got != 64 {
		t.Fatalf("preserved reservation bytes = %d, want 64", got)
	}
	if got := source.closeCalls; got != 1 {
		t.Fatalf("iterator Close calls = %d, want 1", got)
	}

	// Restore the aggregate balance and prove that the returned token is
	// still usable by an internal caller to complete the failed rollback.
	if err := context.consumeBytes(64); err != nil {
		t.Fatalf("restore aggregate balance: %v", err)
	}
	if err := reservation.Release(); err != nil {
		t.Fatalf("retry reservation Release: %v", err)
	}
	if got := reservation.Bytes(); got != 0 {
		t.Fatalf("reservation bytes after retry = %d, want 0", got)
	}
	if got := context.BytesConsumed(); got != 0 {
		t.Fatalf("context bytes after retry = %d, want 0", got)
	}
}
