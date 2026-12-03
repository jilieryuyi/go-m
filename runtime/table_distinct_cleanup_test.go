package runtime

import (
	"errors"
	"testing"
)

func TestDistinctCloseReleasesPendingRowAndAllIndexes(t *testing.T) {
	closeErr := errors.New("distinct source close failed")
	pending := mustRecord(t, RecordField{Name: "payload", Value: ListValue(TextValue("large-retained-value"))})
	inner := &lifecycleTestIterator{closeErr: closeErr}
	iterator := &distinctTableIterator{
		inner: inner,
		seen: map[string]struct{}{"scalar-key": {}},
		fallback: []Value{pending},
		pendingRow: pending,
		hasPendingRow: true,
	}
	for attempt := 1; attempt <= 2; attempt++ {
		if err := iterator.Close(); !errors.Is(err, closeErr) {
			t.Fatalf("Close attempt %d = %v, want original close error", attempt, err)
		}
	}
	if iterator.pendingRow.IsValid() || iterator.hasPendingRow {
		t.Fatalf("pending source row retained after Close: valid=%t hasPending=%t", iterator.pendingRow.IsValid(), iterator.hasPendingRow)
	}
	if iterator.seen != nil || iterator.fallback != nil {
		t.Fatalf("distinct indexes retained after Close: seen=%v fallback=%v", iterator.seen, iterator.fallback)
	}
	if inner.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly once", inner.closeCalls)
	}
}
