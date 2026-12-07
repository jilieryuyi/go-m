package runtime

import (
	"context"
	"errors"
	"testing"
)

func delayedBufferOptions(t *testing.T, mode int64) Value {
	t.Helper()
	options, err := RecordValue(RecordField{Name: "BufferMode", Value: NumberFromInt64(mode)})
	if err != nil { t.Fatal(err) }
	return options
}

func TestTableBufferDelayedDefersAndCachesMaterialization(t *testing.T) {
	rows := []Value{retryTestRow(1), retryTestRow(2)}
	opens := 0
	var sourceIterator *trackedBufferTableIterator
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		sourceIterator = &trackedBufferTableIterator{rows: rows}
		return sourceIterator, nil
	})
	if err != nil { t.Fatal(err) }

	result, err := tableBuffer([]Value{TableValue(source), delayedBufferOptions(t, 1)}, NewEvaluationContext())
	if err != nil { t.Fatalf("Table.Buffer delayed: %v", err) }
	buffered, _ := result.Table()
	if opens != 0 { t.Fatalf("source opened during delayed construction %d times, want zero", opens) }
	if buffered.Plan().Operation != "Buffer" || buffered.Plan().Details != "mode=Delayed" {
		t.Fatalf("delayed plan=%+v, want Buffer mode=Delayed", buffered.Plan())
	}

	for pass := 0; pass < 2; pass++ {
		count, countErr := buffered.CountRows(NewEvaluationContext())
		if countErr != nil || count != 2 {
			t.Fatalf("pass %d count=%d err=%v, want 2", pass, count, countErr)
		}
	}
	if opens != 1 { t.Fatalf("source opened %d times after repeated scans, want once", opens) }
	if sourceIterator.closed != 1 { t.Fatalf("source close count=%d, want once", sourceIterator.closed) }
}

func TestTableBufferDelayedRetriesTransientMaterializationFailure(t *testing.T) {
	rows := []Value{retryTestRow(1)}
	opens := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		return &trackedBufferTableIterator{rows: rows}, nil
	})
	if err != nil { t.Fatal(err) }

	result, err := tableBuffer([]Value{TableValue(source), delayedBufferOptions(t, 1)}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	buffered, _ := result.Table()

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, countErr := buffered.CountRows(NewEvaluationContextWithContext(cancelled)); !errors.Is(countErr, context.Canceled) {
		t.Fatalf("cancelled first materialization error=%v, want context.Canceled", countErr)
	}
	if opens != 1 { t.Fatalf("opens after cancelled attempt=%d, want 1", opens) }

	count, err := buffered.CountRows(NewEvaluationContext())
	if err != nil || count != 1 { t.Fatalf("retry count=%d err=%v, want 1", count, err) }
	if opens != 2 { t.Fatalf("opens after retry=%d, want 2", opens) }

	count, err = buffered.CountRows(NewEvaluationContext())
	if err != nil || count != 1 { t.Fatalf("cached scan count=%d err=%v, want 1", count, err) }
	if opens != 2 { t.Fatalf("cached scan reopened source; opens=%d, want 2", opens) }
}

func TestTableBufferRejectsInvalidBufferMode(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "id"}}, []Value{retryTestRow(1)})
	if err != nil { t.Fatal(err) }
	for _, mode := range []int64{-1, 2} {
		if _, err := tableBuffer([]Value{TableValue(source), delayedBufferOptions(t, mode)}, NewEvaluationContext()); err == nil {
			t.Fatalf("BufferMode %d unexpectedly accepted", mode)
		}
	}
}

func TestStandardLibraryExposesBufferModeAndTableBufferOptions(t *testing.T) {
	library, err := NewStandardLibrary()
	if err != nil { t.Fatal(err) }
	mode, ok := library["BufferMode"]
	if !ok { t.Fatal("BufferMode module is missing") }
	delayed, found := mode.Field("Delayed")
	if !found || delayed.String() != "1" { t.Fatalf("BufferMode.Delayed=%v found=%t, want 1", delayed, found) }
	tableModule, ok := library["Table"]
	if !ok { t.Fatal("Table module is missing") }
	buffer, found := tableModule.Field("Buffer")
	if !found { t.Fatal("Table.Buffer is missing") }
	fn, ok := buffer.Function()
	if !ok || len(fn.Parameters) != 2 || !fn.Parameters[1].Optional {
		t.Fatalf("Table.Buffer descriptor=%v, want optional options parameter", buffer)
	}
}

func TestTableBufferDelayedIsAvailableThroughMStandardLibrary(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.RowCount(Table.Buffer(Table.FromRecords({[id = 1], [id = 2]}), [BufferMode = BufferMode.Delayed]))`)
	if value.String() != "2" {
		t.Fatalf("delayed Table.Buffer row count=%s, want 2", value.String())
	}
}
