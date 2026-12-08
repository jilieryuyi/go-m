package runtime

import "testing"

// The delayed state, not an individual reader cursor, owns the retained
// snapshot reservation. Closing one reader must not discard the shared charge.
func TestTableBufferDelayedStateRetainsPublishedSnapshotReservation(t *testing.T) {
	rows := []Value{retryTestRow(1), retryTestRow(2)}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &trackedBufferTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	context := NewEvaluationContext()
	state := newDelayedBufferState()
	reader := &delayedBufferIterator{source: source, state: state}
	row, ok, err := reader.Next(context)
	if err != nil || !ok {
		t.Fatalf("first delayed read=(row=%v, ok=%t, err=%v)", row, ok, err)
	}
	if state.snapshot == nil {
		t.Fatal("successful delayed read did not publish its snapshot")
	}
	if state.reservation == nil {
		t.Fatal("published delayed snapshot has no retained reservation owner")
	}
	if got, want := state.reservation.Bytes(), int64(64+len(rows)*24); got != want {
		t.Fatalf("snapshot reservation bytes=%d, want schema plus row slots %d", got, want)
	}
	if state.reservation.Context() != context {
		t.Fatal("snapshot reservation is not owned by the materializing EvaluationContext")
	}

	if err := reader.Close(); err != nil {
		t.Fatalf("close first reader: %v", err)
	}
	if got, want := state.reservation.Bytes(), int64(64+len(rows)*24); got != want {
		t.Fatalf("closing one reader changed shared snapshot reservation from %d to %d", want, got)
	}

	independent := &delayedBufferIterator{source: source, state: state}
	defer independent.Close()
	second, secondOK, secondErr := independent.Next(NewEvaluationContext())
	if secondErr != nil || !secondOK {
		t.Fatalf("independent delayed read=(row=%v, ok=%t, err=%v)", second, secondOK, secondErr)
	}
	if got, want := state.reservation.Bytes(), int64(64+len(rows)*24); got != want {
		t.Fatalf("independent reader changed retained snapshot reservation to %d, want %d", got, want)
	}
}
