package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestTableBufferDelayedDetachesSourceGraphAfterSnapshotPublication(t *testing.T) {
	ancestor, err := NewTable([]TableColumn{{Name: "id"}}, []Value{retryTestRow(0)})
	if err != nil {
		t.Fatal(err)
	}
	rows := []Value{retryTestRow(1), retryTestRow(2)}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// The source's lineage is intentionally non-empty so the test can detect
	// an accidental provenance edge retained by the private materialization.
	source.planSources = []*Table{ancestor}
	state := newDelayedBufferState()
	reader := &delayedBufferIterator{source: source, state: state}

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ok, nextErr := reader.Next(NewEvaluationContextWithContext(cancelled)); ok || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("pre-canceled Next=(ok=%t, err=%v), want context.Canceled", ok, nextErr)
	}
	if reader.source != source {
		t.Fatal("source reference was dropped before materialization could be retried")
	}
	if state.snapshot != nil {
		t.Fatal("pre-canceled read unexpectedly published a snapshot")
	}

	row, ok, nextErr := reader.Next(NewEvaluationContext())
	if nextErr != nil || !ok {
		t.Fatalf("successful Next=(row=%v, ok=%t, err=%v)", row, ok, nextErr)
	}
	if reader.source != nil {
		t.Fatal("reader retains original source after shared snapshot publication")
	}
	if state.snapshot == nil {
		t.Fatal("successful read did not publish a snapshot")
	}
	if len(state.snapshot.planSources) != 0 {
		t.Fatalf("private snapshot retains %d source-graph edges, want none", len(state.snapshot.planSources))
	}
	if len(source.planSources) != 1 || source.planSources[0] != ancestor {
		t.Fatal("detaching the private snapshot mutated the original source lineage")
	}
	if state.reservation == nil || state.reservation.Bytes() == 0 {
		t.Fatal("published snapshot reservation was not retained")
	}
	if err := reader.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if reader.state != nil {
		t.Fatal("closed reader retains shared snapshot state")
	}
}

func TestTableBufferDelayedCloseBeforeFirstReadDropsSourceReference(t *testing.T) {
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		t.Fatal("source iterator must not be opened by Close")
		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	reader := &delayedBufferIterator{source: source, state: newDelayedBufferState()}
	if err := reader.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if reader.source != nil {
		t.Fatal("closed reader retains source table")
	}
	if reader.state != nil {
		t.Fatal("Close retained shared state before first read")
	}
}

func TestTableBufferDelayedReadersReleaseLocalReferencesIndependently(t *testing.T) {
	snapshot, err := NewTable([]TableColumn{{Name: "id"}}, []Value{retryTestRow(11), retryTestRow(12)})
	if err != nil {
		t.Fatal(err)
	}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		t.Fatal("published snapshot must prevent reopening source")
		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	state := newDelayedBufferState()
	state.snapshot = snapshot

	first := &delayedBufferIterator{source: source, state: state}
	second := &delayedBufferIterator{source: source, state: state}

	if _, ok, err := first.Next(NewEvaluationContext()); err != nil || !ok {
		t.Fatalf("first reader Next=(ok=%t, err=%v)", ok, err)
	}
	if first.source != nil || first.state != state {
		t.Fatal("first reader did not release only its source reference")
	}
	if err := first.Close(); err != nil {
		t.Fatalf("close first reader: %v", err)
	}
	if first.state != nil {
		t.Fatal("closed first reader retains shared state")
	}
	if state.snapshot != snapshot {
		t.Fatal("closing first reader discarded the shared snapshot")
	}

	if _, ok, err := second.Next(NewEvaluationContext()); err != nil || !ok {
		t.Fatalf("second reader Next after first Close=(ok=%t, err=%v)", ok, err)
	}
	if second.source != nil || second.state != state {
		t.Fatal("second reader did not release its own source reference")
	}
	if err := second.Close(); err != nil {
		t.Fatalf("close second reader: %v", err)
	}
	if state.snapshot != snapshot {
		t.Fatal("closing all cursors unexpectedly mutated table-owned snapshot state")
	}
}

func TestTableBufferDelayedPlanSnapshotDoesNotRetainSourceTable(t *testing.T) {
	ancestor, err := NewTable([]TableColumn{{Name: "id"}}, []Value{retryTestRow(0)})
	if err != nil {
		t.Fatal(err)
	}
	source, err := NewTable([]TableColumn{{Name: "id"}}, []Value{retryTestRow(1)})
	if err != nil {
		t.Fatal(err)
	}
	source.planOperation = "Filter"
	source.planDetails = "predicates=1"
	source.planSources = []*Table{ancestor}

	value, err := tableBuffer([]Value{TableValue(source), delayedBufferOptions(t, 1)}, NewEvaluationContext())
	if err != nil {
		t.Fatalf("delayed Table.Buffer: %v", err)
	}
	buffered, ok := value.Table()
	if !ok || buffered == nil {
		t.Fatal("delayed Table.Buffer did not return a table")
	}
	if len(buffered.planSources) != 0 {
		t.Fatalf("delayed Buffer retains %d source Table pointers, want none", len(buffered.planSources))
	}
	if len(buffered.planSourceNodes) != 1 {
		t.Fatalf("detached plan children=%d, want one", len(buffered.planSourceNodes))
	}
	plan := buffered.Plan()
	if plan.Operation != "Buffer" || len(plan.Children) != 1 {
		t.Fatalf("Buffer plan=%+v, want one detached source child", plan)
	}
	if plan.Children[0].Operation != "Filter" || plan.Children[0].Details != "predicates=1" {
		t.Fatalf("detached source plan=%+v, want Filter metadata", plan.Children[0])
	}
	if len(plan.Children[0].Children) != 1 || plan.Children[0].Children[0].Operation != "Materialized" {
		t.Fatalf("detached ancestor plan=%+v, want Materialized child", plan.Children[0])
	}
	if len(buffered.planSourceNodes[0].Children) != 1 {
		t.Fatal("detached plan snapshot lost its nested child metadata")
	}
	plan.Children[0].Operation = "Corrupted"
	plan.Children[0].Children[0].OutputColumns[0] = "corrupted"
	repeated := buffered.Plan()
	if repeated.Children[0].Operation != "Filter" || repeated.Children[0].Children[0].OutputColumns[0] != "id" {
		t.Fatalf("mutating a returned Plan changed the stored snapshot: %+v", repeated.Children[0])
	}
}
