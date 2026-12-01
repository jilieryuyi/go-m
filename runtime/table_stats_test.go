package runtime

import (
	"errors"
	"testing"
	"time"
)

func TestTableIterateWithStatsMeasuresDeliveredRows(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	}
	opens := 0
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	iterator, stats, err := table.IterateWithStats()
	if err != nil {
		t.Fatal(err)
	}
	if opens != 1 {
		t.Fatalf("source opens = %d, want 1", opens)
	}
	before := stats.Snapshot()
	if before.NextCalls != 0 || before.RowsReturned != 0 || before.Closed {
		t.Fatalf("initial stats = %#v", before)
	}
	for i := 0; i < 2; i++ {
		if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || !ok {
			t.Fatalf("Next %d: ok=%v err=%v", i+1, ok, err)
		}
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF: ok=%v err=%v", ok, err)
	}
	got := stats.Snapshot()
	if got.NextCalls != 3 || got.RowsReturned != 2 || got.NextErrors != 0 || !got.Closed {
		t.Fatalf("final stats = %#v", got)
	}
	if got.Elapsed < 0 || got.Elapsed > time.Minute {
		t.Fatalf("elapsed = %s", got.Elapsed)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if again := stats.Snapshot(); again.NextCalls != 3 || again.RowsReturned != 2 {
		t.Fatalf("stats changed after idempotent close: %#v", again)
	}
}

func TestTableIterateWithStatsCapturesErrorsAndClose(t *testing.T) {
	sourceErr := errors.New("stats source failure")
	closeErr := errors.New("stats close failure")
	inner := &lifecycleTestIterator{nextErr: sourceErr, closeErr: closeErr}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	iterator, stats, err := table.IterateWithStats()
	if err != nil {
		t.Fatal(err)
	}
	_, ok, gotErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(gotErr, sourceErr) || !errors.Is(gotErr, closeErr) {
		t.Fatalf("Next: ok=%v err=%v", ok, gotErr)
	}
	snapshot := stats.Snapshot()
	if snapshot.NextCalls != 1 || snapshot.RowsReturned != 0 || snapshot.NextErrors != 1 || !snapshot.Closed {
		t.Fatalf("error stats = %#v", snapshot)
	}
	if snapshot.CloseError != closeErr.Error() {
		t.Fatalf("close error = %q, want %q", snapshot.CloseError, closeErr)
	}
	if snapshot.LastError == "" {
		t.Fatal("LastError is empty")
	}
	if inner.closeCalls != 1 {
		t.Fatalf("source close calls = %d, want 1", inner.closeCalls)
	}
}

func TestTableIterateWithStatsCapturesEarlyClose(t *testing.T) {
	inner := &lifecycleTestIterator{}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	iterator, stats, err := table.IterateWithStats()
	if err != nil {
		t.Fatal(err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	got := stats.Snapshot()
	if !got.Closed || got.NextCalls != 0 || got.RowsReturned != 0 {
		t.Fatalf("early-close stats = %#v", got)
	}
	if inner.closeCalls != 1 {
		t.Fatalf("source close calls = %d, want 1", inner.closeCalls)
	}
}
