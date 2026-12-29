package runtime

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

func delayedBufferOptions(t *testing.T, mode int64) Value {
	t.Helper()
	options, err := RecordValue(RecordField{Name: "BufferMode", Value: NumberFromInt64(mode)})
	if err != nil {
		t.Fatal(err)
	}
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
	if err != nil {
		t.Fatal(err)
	}

	result, err := tableBuffer([]Value{TableValue(source), delayedBufferOptions(t, 1)}, NewEvaluationContext())
	if err != nil {
		t.Fatalf("Table.Buffer delayed: %v", err)
	}
	buffered, _ := result.Table()
	if opens != 0 {
		t.Fatalf("source opened during delayed construction %d times, want zero", opens)
	}
	if buffered.Plan().Operation != "Buffer" || buffered.Plan().Details != "mode=Delayed" {
		t.Fatalf("delayed plan=%+v, want Buffer mode=Delayed", buffered.Plan())
	}

	for pass := 0; pass < 2; pass++ {
		count, countErr := buffered.CountRows(NewEvaluationContext())
		if countErr != nil || count != 2 {
			t.Fatalf("pass %d count=%d err=%v, want 2", pass, count, countErr)
		}
	}
	if opens != 1 {
		t.Fatalf("source opened %d times after repeated scans, want once", opens)
	}
	if sourceIterator.closed != 1 {
		t.Fatalf("source close count=%d, want once", sourceIterator.closed)
	}
}

func TestTableBufferDelayedRetriesTransientMaterializationFailure(t *testing.T) {
	rows := []Value{retryTestRow(1)}
	opens := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		return &trackedBufferTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	result, err := tableBuffer([]Value{TableValue(source), delayedBufferOptions(t, 1)}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	buffered, _ := result.Table()

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, countErr := buffered.CountRows(NewEvaluationContextWithContext(cancelled)); !errors.Is(countErr, context.Canceled) {
		t.Fatalf("cancelled first materialization error=%v, want context.Canceled", countErr)
	}
	// CountRows checks cancellation before requesting the first row. The
	// delayed source iterator must therefore remain unopened on this preflight
	// cancellation; the following live retry opens it exactly once.
	if opens != 0 {
		t.Fatalf("opens after pre-cancelled attempt=%d, want 0", opens)
	}

	count, err := buffered.CountRows(NewEvaluationContext())
	if err != nil || count != 1 {
		t.Fatalf("retry count=%d err=%v, want 1", count, err)
	}
	if opens != 1 {
		t.Fatalf("opens after retry=%d, want 1", opens)
	}

	count, err = buffered.CountRows(NewEvaluationContext())
	if err != nil || count != 1 {
		t.Fatalf("cached scan count=%d err=%v, want 1", count, err)
	}
	if opens != 1 {
		t.Fatalf("cached scan reopened source; opens=%d, want 1", opens)
	}
}

func TestTableBufferRejectsInvalidBufferMode(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "id"}}, []Value{retryTestRow(1)})
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []int64{-1, 2} {
		if _, err := tableBuffer([]Value{TableValue(source), delayedBufferOptions(t, mode)}, NewEvaluationContext()); err == nil {
			t.Fatalf("BufferMode %d unexpectedly accepted", mode)
		}
	}
}

func TestStandardLibraryExposesBufferModeAndTableBufferOptions(t *testing.T) {
	library, err := NewStandardLibrary()
	if err != nil {
		t.Fatal(err)
	}
	mode, ok := library["BufferMode"]
	if !ok {
		t.Fatal("BufferMode module is missing")
	}
	delayed, found := mode.Field("Delayed")
	if !found || delayed.String() != "1" {
		t.Fatalf("BufferMode.Delayed=%v found=%t, want 1", delayed, found)
	}
	tableModule, ok := library["Table"]
	if !ok {
		t.Fatal("Table module is missing")
	}
	buffer, found := tableModule.Field("Buffer")
	if !found {
		t.Fatal("Table.Buffer is missing")
	}
	if buffer.Kind() != KindFunction {
		t.Fatalf("Table.Buffer kind=%v, want function", buffer.Kind())
	}
}

func TestTableBufferDelayedIsAvailableThroughMStandardLibrary(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.RowCount(Table.Buffer(Table.FromRecords({[id = 1], [id = 2]}), [BufferMode = BufferMode.Delayed]))`)
	if value.String() != "2" {
		t.Fatalf("delayed Table.Buffer row count=%s, want 2", value.String())
	}
}

type delayedBufferTerminalFailureIterator struct {
	readErr  error
	closeErr error
	closed   int
}

func (it *delayedBufferTerminalFailureIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, it.readErr
}

func (it *delayedBufferTerminalFailureIterator) Close() error {
	it.closed++
	return it.closeErr
}

func (it *delayedBufferTerminalFailureIterator) tableIteratorCleanupPending() bool { return false }

func TestDelayedBufferClosesAndCachesPermanentIteratorFailure(t *testing.T) {
	readErr := errors.New("delayed buffer source read failed")
	closeErr := errors.New("delayed buffer source close failed")
	inner := &delayedBufferTerminalFailureIterator{readErr: readErr, closeErr: closeErr}
	iterator := &delayedBufferIterator{inner: inner}

	for attempt := 1; attempt <= 2; attempt++ {
		_, ok, err := iterator.Next(NewEvaluationContext())
		if ok || !errors.Is(err, readErr) || !errors.Is(err, closeErr) {
			t.Fatalf("Next attempt %d = (ok=%t, err=%v), want read and close failures", attempt, ok, err)
		}
		if inner.closed != 1 {
			t.Fatalf("source Close calls after attempt %d = %d, want exactly 1", attempt, inner.closed)
		}
		if iterator.inner != nil {
			t.Fatalf("source iterator retained after terminal failure on attempt %d", attempt)
		}
	}
	if err := iterator.Close(); !errors.Is(err, closeErr) {
		t.Fatalf("Close after terminal failure = %v, want cached close error", err)
	}
}

func TestTableBufferDelayedConcurrentFirstReadersShareOneSnapshot(t *testing.T) {
	rows := []Value{retryTestRow(1), retryTestRow(2), retryTestRow(3)}
	var factoryMu sync.Mutex
	opens := 0
	var sourceIterators []*trackedBufferTableIterator
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		factoryMu.Lock()
		defer factoryMu.Unlock()
		opens++
		iterator := &trackedBufferTableIterator{rows: rows}
		sourceIterators = append(sourceIterators, iterator)
		return iterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	result, err := tableBuffer([]Value{TableValue(source), delayedBufferOptions(t, 1)}, NewEvaluationContext())
	if err != nil {
		t.Fatalf("Table.Buffer delayed: %v", err)
	}
	buffered, _ := result.Table()

	const readers = 12
	var wg sync.WaitGroup
	errs := make(chan error, readers)
	for i := 0; i < readers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			count, countErr := buffered.CountRows(NewEvaluationContext())
			if countErr != nil {
				errs <- countErr
				return
			}
			if count != int64(len(rows)) {
				errs <- fmt.Errorf("CountRows=%d, want %d", count, len(rows))
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("concurrent delayed reader: %v", err)
	}

	factoryMu.Lock()
	defer factoryMu.Unlock()
	if opens != 1 {
		t.Fatalf("source opened %d times across concurrent first readers, want exactly once", opens)
	}
	if len(sourceIterators) != 1 || sourceIterators[0].closed != 1 {
		t.Fatalf("source iterators=%d close_count=%d, want one iterator closed once", len(sourceIterators), func() int {
			if len(sourceIterators) == 0 {
				return 0
			}
			return sourceIterators[0].closed
		}())
	}
}

func TestTableBufferDelayedSnapshotBytesChargedOnlyToMaterializingContext(t *testing.T) {
	rows := []Value{retryTestRow(1), retryTestRow(2), retryTestRow(3)}
	opens := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := tableBuffer([]Value{TableValue(source), delayedBufferOptions(t, 1)}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	buffered, _ := result.Table()

	first := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	if count, countErr := buffered.CountRows(first); countErr != nil || count != int64(len(rows)) {
		t.Fatalf("first CountRows=%d err=%v, want %d", count, countErr, len(rows))
	}
	firstBytes := first.BytesConsumed()
	if firstBytes == 0 {
		t.Fatal("first materializing context was not charged for the retained snapshot")
	}

	second := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	if count, countErr := buffered.CountRows(second); countErr != nil || count != int64(len(rows)) {
		t.Fatalf("second CountRows=%d err=%v, want %d", count, countErr, len(rows))
	}
	if got := second.BytesConsumed(); got != 0 {
		t.Fatalf("second reader charged %d snapshot bytes, want 0", got)
	}
	if got := first.BytesConsumed(); got != firstBytes {
		t.Fatalf("first context charge changed from %d to %d after another reader", firstBytes, got)
	}
	if opens != 1 {
		t.Fatalf("source opened %d times, want one shared materialization", opens)
	}
}

type delayedBufferCancelAfterFirstRowIterator struct {
	row    Value
	cancel context.CancelFunc
	done   bool
	closed int
}

func (it *delayedBufferCancelAfterFirstRowIterator) Next(*EvaluationContext) (Value, bool, error) {
	if it.done {
		return Value{}, false, nil
	}
	it.done = true
	row := it.row
	it.cancel()
	return row, true, nil
}

func (it *delayedBufferCancelAfterFirstRowIterator) Close() error {
	it.closed++
	return nil
}

func (it *delayedBufferCancelAfterFirstRowIterator) tableIteratorCleanupPending() bool { return false }

func TestTableBufferDelayedFailedPartialMaterializationRollsBackSnapshotBytes(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	iterator := &delayedBufferCancelAfterFirstRowIterator{
		row:    retryTestRow(1),
		cancel: cancel,
	}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return iterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := tableBuffer([]Value{TableValue(source), delayedBufferOptions(t, 1)}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	buffered, _ := result.Table()

	evaluation := NewEvaluationContextWithContext(host)
	if _, countErr := buffered.CountRows(evaluation); !errors.Is(countErr, context.Canceled) {
		t.Fatalf("CountRows error = %v, want context.Canceled", countErr)
	}
	if got := evaluation.BytesConsumed(); got != 0 {
		t.Fatalf("failed partial delayed snapshot retained %d bytes, want complete rollback", got)
	}
	if iterator.closed != 1 {
		t.Fatalf("source iterator close count=%d, want exactly once", iterator.closed)
	}
}

func TestTableBufferDelayedTransientFailureCanRetryAndPublishSnapshot(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	first := &delayedBufferCancelAfterFirstRowIterator{
		row:    retryTestRow(1),
		cancel: cancel,
	}
	rows := []Value{retryTestRow(1), retryTestRow(2), retryTestRow(3)}
	var opens int
	var second *trackedBufferTableIterator
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		if opens == 1 {
			return first, nil
		}
		second = &trackedBufferTableIterator{rows: rows}
		return second, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := tableBuffer([]Value{TableValue(source), delayedBufferOptions(t, 1)}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	buffered, _ := result.Table()

	failedContext := NewEvaluationContextWithContext(host)
	if _, countErr := buffered.CountRows(failedContext); !errors.Is(countErr, context.Canceled) {
		t.Fatalf("first CountRows error = %v, want context.Canceled", countErr)
	}
	if got := failedContext.BytesConsumed(); got != 0 {
		t.Fatalf("failed materialization retained %d bytes, want zero", got)
	}
	if first.closed != 1 {
		t.Fatalf("first source iterator close count=%d, want exactly once", first.closed)
	}
	if opens != 1 {
		t.Fatalf("source opened %d times after transient failure, want one", opens)
	}

	retryContext := NewEvaluationContext()
	if count, countErr := buffered.CountRows(retryContext); countErr != nil || count != int64(len(rows)) {
		t.Fatalf("retry CountRows=%d err=%v, want %d rows", count, countErr, len(rows))
	}
	if got := retryContext.BytesConsumed(); got == 0 {
		t.Fatal("successful retry did not retain and charge the published snapshot")
	}
	if opens != 2 {
		t.Fatalf("source opened %d times after retry, want exactly two", opens)
	}
	if second == nil || second.closed != 1 {
		t.Fatalf("retry source iterator=%v, want one iterator closed exactly once", second)
	}

	// A later independent traversal must reuse the published snapshot rather
	// than opening the source or charging the retained snapshot a second time.
	laterContext := NewEvaluationContext()
	if count, countErr := buffered.CountRows(laterContext); countErr != nil || count != int64(len(rows)) {
		t.Fatalf("later CountRows=%d err=%v, want %d rows", count, countErr, len(rows))
	}
	if got := laterContext.BytesConsumed(); got != 0 {
		t.Fatalf("later reader charged %d bytes for an existing snapshot, want zero", got)
	}
	if opens != 2 {
		t.Fatalf("source reopened after snapshot publication: opens=%d, want 2", opens)
	}
}

type delayedBufferGateCancelIterator struct {
	row     Value
	entered chan struct{}
	release chan struct{}
	cancel  context.CancelFunc
	once    sync.Once
	closed  int
}

func (it *delayedBufferGateCancelIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.once.Do(func() { close(it.entered) })
	<-it.release
	it.cancel()
	return it.row, true, nil
}

func (it *delayedBufferGateCancelIterator) Close() error {
	it.closed++
	return nil
}

func (it *delayedBufferGateCancelIterator) tableIteratorCleanupPending() bool { return false }

func TestTableBufferDelayedConcurrentReaderTakesOverAfterTransientFailure(t *testing.T) {
	hostA, cancelA := context.WithCancel(context.Background())
	first := &delayedBufferGateCancelIterator{
		row:     retryTestRow(1),
		entered: make(chan struct{}),
		release: make(chan struct{}),
		cancel:  cancelA,
	}
	rows := []Value{retryTestRow(1), retryTestRow(2), retryTestRow(3)}
	var opens int
	var retryIterator *trackedBufferTableIterator
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		if opens == 1 {
			return first, nil
		}
		retryIterator = &trackedBufferTableIterator{rows: rows}
		return retryIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := tableBuffer([]Value{TableValue(source), delayedBufferOptions(t, 1)}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	buffered, _ := result.Table()

	type outcome struct {
		count int64
		err   error
		bytes int64
	}
	aDone := make(chan outcome, 1)
	bDone := make(chan outcome, 1)
	go func() {
		evaluation := NewEvaluationContextWithContext(hostA)
		count, countErr := buffered.CountRows(evaluation)
		aDone <- outcome{count: count, err: countErr, bytes: evaluation.BytesConsumed()}
	}()

	// Wait until A owns the delayed materialization lock and is blocked inside
	// its source iterator. B then queues behind A before A is allowed to fail.
	<-first.entered
	go func() {
		evaluation := NewEvaluationContext()
		count, countErr := buffered.CountRows(evaluation)
		bDone <- outcome{count: count, err: countErr, bytes: evaluation.BytesConsumed()}
	}()
	close(first.release)

	a := <-aDone
	if !errors.Is(a.err, context.Canceled) {
		t.Fatalf("reader A error=%v, want context.Canceled", a.err)
	}
	if a.bytes != 0 {
		t.Fatalf("reader A retained %d bytes after failed attempt, want zero", a.bytes)
	}
	if first.closed != 1 {
		t.Fatalf("reader A source iterator close count=%d, want exactly once", first.closed)
	}

	b := <-bDone
	if b.err != nil || b.count != int64(len(rows)) {
		t.Fatalf("reader B CountRows=%d err=%v, want %d rows", b.count, b.err, len(rows))
	}
	if b.bytes == 0 {
		t.Fatal("reader B successfully published snapshot without retaining its snapshot budget")
	}
	if opens != 2 {
		t.Fatalf("source factory opened %d times, want failed A plus successful B", opens)
	}
	if retryIterator == nil || retryIterator.closed != 1 {
		t.Fatalf("reader B retry iterator=%v, want one iterator closed exactly once", retryIterator)
	}

	// Reader C must observe B's published snapshot, not start a third attempt.
	readerC := NewEvaluationContext()
	if count, countErr := buffered.CountRows(readerC); countErr != nil || count != int64(len(rows)) {
		t.Fatalf("reader C CountRows=%d err=%v, want %d rows", count, countErr, len(rows))
	}
	if readerC.BytesConsumed() != 0 {
		t.Fatalf("reader C charged %d bytes for B's retained snapshot, want zero", readerC.BytesConsumed())
	}
	if opens != 2 {
		t.Fatalf("reader C reopened source; opens=%d, want 2", opens)
	}
}

func TestTableBufferDelayedCachesPermanentMaterializationFailure(t *testing.T) {
	readErr := errors.New("permanent delayed buffer source failure")
	closeErr := errors.New("permanent delayed buffer source close failure")
	var opens int
	var sourceIterators []*delayedBufferTerminalFailureIterator
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		iterator := &delayedBufferTerminalFailureIterator{readErr: readErr, closeErr: closeErr}
		sourceIterators = append(sourceIterators, iterator)
		return iterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := tableBuffer([]Value{TableValue(source), delayedBufferOptions(t, 1)}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	buffered, _ := result.Table()

	for attempt := 1; attempt <= 3; attempt++ {
		_, countErr := buffered.CountRows(NewEvaluationContext())
		if !errors.Is(countErr, readErr) || !errors.Is(countErr, closeErr) {
			t.Fatalf("attempt %d error=%v, want cached read and close failures", attempt, countErr)
		}
		if opens != 1 {
			t.Fatalf("source opened %d times after attempt %d, want permanent failure cached after first attempt", opens, attempt)
		}
	}
	if len(sourceIterators) != 1 || sourceIterators[0].closed != 1 {
		t.Fatalf("source iterators=%d close count=%d, want one iterator closed once", len(sourceIterators), func() int {
			if len(sourceIterators) == 0 {
				return 0
			}
			return sourceIterators[0].closed
		}())
	}
}

type delayedBufferGateIterator struct {
	row     Value
	entered chan struct{}
	release chan struct{}
	closed  int
}

func (it *delayedBufferGateIterator) Next(*EvaluationContext) (Value, bool, error) {
	close(it.entered)
	<-it.release
	return it.row, true, nil
}

func (it *delayedBufferGateIterator) Close() error {
	it.closed++
	return nil
}

func (it *delayedBufferGateIterator) tableIteratorCleanupPending() bool { return false }

func TestDelayedBufferSerializesConcurrentNextAndClose(t *testing.T) {
	inner := &delayedBufferGateIterator{
		row:     retryTestRow(42),
		entered: make(chan struct{}),
		release: make(chan struct{}),
	}
	iterator := &delayedBufferIterator{inner: inner}
	type nextResult struct {
		row Value
		ok  bool
		err error
	}
	nextDone := make(chan nextResult, 1)
	go func() {
		row, ok, err := iterator.Next(NewEvaluationContext())
		nextDone <- nextResult{row: row, ok: ok, err: err}
	}()
	<-inner.entered

	closeStarted := make(chan struct{})
	closeDone := make(chan error, 1)
	go func() {
		close(closeStarted)
		closeDone <- iterator.Close()
	}()
	<-closeStarted
	close(inner.release)

	next := <-nextDone
	if next.err != nil || !next.ok || next.row.String() != retryTestRow(42).String() {
		t.Fatalf("Next result=(%v, %t, %v), want row 42", next.row, next.ok, next.err)
	}
	if err := <-closeDone; err != nil {
		t.Fatalf("concurrent Close error=%v, want nil", err)
	}
	if inner.closed != 1 {
		t.Fatalf("inner Close calls=%d, want exactly one", inner.closed)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || err != nil {
		t.Fatalf("Next after concurrent Close=(ok=%t, err=%v), want clean closed state", ok, err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated Close error=%v, want cached nil", err)
	}
	if inner.closed != 1 {
		t.Fatalf("inner Close calls after repeated Close=%d, want exactly one", inner.closed)
	}
}

func TestDelayedBufferMaterializationGateWaitIsContextCancelable(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "id"}}, []Value{retryTestRow(7)})
	if err != nil {
		t.Fatal(err)
	}
	value, err := tableBuffer([]Value{TableValue(source), delayedBufferOptions(t, 1)}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	buffered, _ := value.Table()
	iterator, err := buffered.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	delayed, ok := delayedBufferUnder(iterator)
	if !ok {
		t.Fatalf("iterator type=%T, want *delayedBufferIterator", iterator)
	}

	// Hold the shared state gate as if another reader were materializing the
	// source. This reader must be able to abandon the wait independently.
	<-delayed.state.gate
	host, cancel := context.WithCancel(context.Background())
	cancel()
	_, rowOK, nextErr := delayed.Next(NewEvaluationContextWithContext(host))
	if rowOK || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("Next while gate held=(ok=%t, err=%v), want context.Canceled", rowOK, nextErr)
	}
	delayed.state.gate <- struct{}{}

	count := 0
	for {
		_, ok, nextErr := delayed.Next(NewEvaluationContext())
		if nextErr != nil {
			t.Fatalf("Next after canceled wait: %v", nextErr)
		}
		if !ok {
			break
		}
		count++
	}
	if count != 1 {
		t.Fatalf("rows after canceled wait=%d, want 1", count)
	}
}

func TestDelayedBufferCanceledWaitersDoNotConsumeSharedGate(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "id"}}, []Value{retryTestRow(1), retryTestRow(2)})
	if err != nil {
		t.Fatal(err)
	}
	value, err := tableBuffer([]Value{TableValue(source), delayedBufferOptions(t, 1)}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	buffered, _ := value.Table()

	const readers = 16
	iterators := make([]*delayedBufferIterator, readers)
	for i := range iterators {
		iterator, iterateErr := buffered.Iterate()
		if iterateErr != nil {
			t.Fatalf("create reader %d: %v", i, iterateErr)
		}
		var ok bool
		iterators[i], ok = delayedBufferUnder(iterator)
		if !ok {
			t.Fatalf("reader %d iterator type=%T", i, iterator)
		}
	}
	gate := iterators[0].state.gate
	<-gate // Simulate a different reader owning the one-time materialization.

	var wg sync.WaitGroup
	errs := make(chan error, readers)
	for i, iterator := range iterators {
		wg.Add(1)
		go func(index int, current *delayedBufferIterator) {
			defer wg.Done()
			host, cancel := context.WithCancel(context.Background())
			cancel()
			_, ok, nextErr := current.Next(NewEvaluationContextWithContext(host))
			if ok || !errors.Is(nextErr, context.Canceled) {
				errs <- fmt.Errorf("reader %d: Next=(ok=%t, err=%v), want canceled", index, ok, nextErr)
			}
		}(i, iterator)
	}
	wg.Wait()
	close(errs)
	for waitErr := range errs {
		t.Error(waitErr)
	}
	if len(gate) != 0 {
		t.Fatalf("canceled waiters unexpectedly returned or duplicated the held gate token; len=%d", len(gate))
	}
	gate <- struct{}{}

	fresh, err := buffered.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for {
		_, ok, nextErr := fresh.Next(NewEvaluationContext())
		if nextErr != nil {
			t.Fatalf("fresh reader after canceled waiters: %v", nextErr)
		}
		if !ok {
			break
		}
		count++
	}
	if count != 2 {
		t.Fatalf("fresh reader rows=%d, want 2", count)
	}
}

func TestDelayedBufferConcurrentReadersSharePermanentMaterializationFailure(t *testing.T) {
	readErr := errors.New("concurrent permanent delayed buffer read failure")
	closeErr := errors.New("concurrent permanent delayed buffer close failure")
	var opens int
	var sourceIterator *delayedBufferTerminalFailureIterator
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		sourceIterator = &delayedBufferTerminalFailureIterator{readErr: readErr, closeErr: closeErr}
		return sourceIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	value, err := tableBuffer([]Value{TableValue(source), delayedBufferOptions(t, 1)}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	buffered, _ := value.Table()

	const readers = 24
	iterators := make([]TableRowIterator, readers)
	for i := range iterators {
		iterators[i], err = buffered.Iterate()
		if err != nil {
			t.Fatalf("create reader %d: %v", i, err)
		}
	}
	start := make(chan struct{})
	errs := make(chan error, readers)
	var wg sync.WaitGroup
	for i, iterator := range iterators {
		wg.Add(1)
		go func(index int, current TableRowIterator) {
			defer wg.Done()
			<-start
			_, ok, nextErr := current.Next(NewEvaluationContext())
			if ok || !errors.Is(nextErr, readErr) || !errors.Is(nextErr, closeErr) {
				errs <- fmt.Errorf("reader %d: Next=(ok=%t, err=%v), want cached read and close errors", index, ok, nextErr)
			}
			if closeResult := current.Close(); closeResult == nil || !errors.Is(closeResult, readErr) {
				errs <- fmt.Errorf("reader %d Close=%v, want replayed terminal materialization failure", index, closeResult)
			}
		}(i, iterator)
	}
	close(start)
	wg.Wait()
	close(errs)
	for readerErr := range errs {
		t.Error(readerErr)
	}
	if opens != 1 {
		t.Fatalf("source factory calls=%d, want exactly one", opens)
	}
	if sourceIterator == nil || sourceIterator.closed != 1 {
		closed := 0
		if sourceIterator != nil {
			closed = sourceIterator.closed
		}
		t.Fatalf("source iterator close count=%d, want exactly one", closed)
	}
}

func TestDelayedBufferConcurrentReadersSharePublishedSnapshot(t *testing.T) {
	rows := []Value{retryTestRow(10), retryTestRow(20), retryTestRow(30)}
	var opens int
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		return &sliceTableIterator{rows: append([]Value(nil), rows...)}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	value, err := tableBuffer([]Value{TableValue(source), delayedBufferOptions(t, 1)}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	buffered, _ := value.Table()

	const readers = 24
	iterators := make([]TableRowIterator, readers)
	for i := range iterators {
		iterators[i], err = buffered.Iterate()
		if err != nil {
			t.Fatalf("create reader %d: %v", i, err)
		}
	}
	start := make(chan struct{})
	errs := make(chan error, readers)
	var wg sync.WaitGroup
	for i, iterator := range iterators {
		wg.Add(1)
		go func(index int, current TableRowIterator) {
			defer wg.Done()
			<-start
			count := 0
			for {
				_, ok, nextErr := current.Next(NewEvaluationContext())
				if nextErr != nil {
					errs <- fmt.Errorf("reader %d Next: %w", index, nextErr)
					return
				}
				if !ok {
					break
				}
				count++
			}
			if count != len(rows) {
				errs <- fmt.Errorf("reader %d rows=%d, want %d", index, count, len(rows))
			}
		}(i, iterator)
	}
	close(start)
	wg.Wait()
	close(errs)
	for readerErr := range errs {
		t.Error(readerErr)
	}
	if opens != 1 {
		t.Fatalf("source factory calls=%d, want one shared materialization", opens)
	}
}

type delayedBufferBlockingIterator struct {
	entered chan struct{}
	closed  int
}

// delayedBufferUnder peels the schema-validating wrapper Table.Iterate adds so
// tests can reach the concrete delayed-buffer lifecycle state.
func delayedBufferUnder(iterator TableRowIterator) (*delayedBufferIterator, bool) {
	if delayed, ok := iterator.(*delayedBufferIterator); ok {
		return delayed, true
	}
	if validating, ok := iterator.(*validatingTableIterator); ok {
		return delayedBufferUnder(validating.inner)
	}
	return nil, false
}

func (it *delayedBufferBlockingIterator) Next(context *EvaluationContext) (Value, bool, error) {
	close(it.entered)
	<-context.HostContext().Done()
	return Value{}, false, context.HostContext().Err()
}

func (it *delayedBufferBlockingIterator) Close() error {
	it.closed++
	return nil
}

func (it *delayedBufferBlockingIterator) tableIteratorCleanupPending() bool { return false }

func TestDelayedBufferCanceledMaterializerHandsOffToWaitingReader(t *testing.T) {
	rows := []Value{retryTestRow(91), retryTestRow(92)}
	var opens int
	var canceledSource *delayedBufferBlockingIterator
	sourceReady := make(chan *delayedBufferBlockingIterator, 1)
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		if opens == 1 {
			blocking := &delayedBufferBlockingIterator{entered: make(chan struct{})}
			sourceReady <- blocking
			return blocking, nil
		}
		return &trackedBufferTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	value, err := tableBuffer([]Value{TableValue(source), delayedBufferOptions(t, 1)}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	buffered, _ := value.Table()
	first, err := buffered.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	host, cancel := context.WithCancel(context.Background())
	firstDone := make(chan error, 1)
	go func() {
		_, ok, nextErr := first.Next(NewEvaluationContextWithContext(host))
		if ok || !errors.Is(nextErr, context.Canceled) {
			firstDone <- fmt.Errorf("first reader Next=(ok=%t, err=%v), want context.Canceled", ok, nextErr)
			return
		}
		firstDone <- nil
	}()
	// The factory runs on the materializing reader's goroutine, so wait for it
	// to publish the blocking source before observing its entered channel.
	select {
	case canceledSource = <-sourceReady:
	case <-time.After(10 * time.Second):
		cancel()
		t.Fatal("source factory was never invoked by the materializing reader")
	}
	<-canceledSource.entered

	// Iterator construction has no EvaluationContext, so it must remain
	// nonblocking even while another reader owns the shared materialization gate.
	second, err := buffered.Iterate()
	if err != nil {
		t.Fatalf("create reader during active materialization: %v", err)
	}

	secondDone := make(chan error, 1)
	go func() {
		count := 0
		for {
			_, ok, nextErr := second.Next(NewEvaluationContext())
			if nextErr != nil {
				secondDone <- fmt.Errorf("second reader Next: %w", nextErr)
				return
			}
			if !ok {
				break
			}
			count++
		}
		if count != len(rows) {
			secondDone <- fmt.Errorf("second reader rows=%d, want %d", count, len(rows))
			return
		}
		secondDone <- nil
	}()

	cancel()
	if err := <-firstDone; err != nil {
		t.Fatal(err)
	}
	if err := <-secondDone; err != nil {
		t.Fatal(err)
	}
	if opens != 2 {
		t.Fatalf("source factory calls=%d, want canceled attempt plus one successful takeover", opens)
	}
	if canceledSource.closed != 1 {
		t.Fatalf("canceled source iterator close count=%d, want exactly one", canceledSource.closed)
	}

	third, err := buffered.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	thirdCount := 0
	for {
		_, ok, nextErr := third.Next(NewEvaluationContext())
		if nextErr != nil {
			t.Fatalf("third reader Next: %v", nextErr)
		}
		if !ok {
			break
		}
		thirdCount++
	}
	if thirdCount != len(rows) {
		t.Fatalf("third reader rows=%d, want %d", thirdCount, len(rows))
	}
	if opens != 2 {
		t.Fatalf("published snapshot reopened source; opens=%d, want 2", opens)
	}
}

type delayedBufferObservedContext struct {
	context.Context
	doneCalled chan struct{}
	once       sync.Once
}

func (ctx *delayedBufferObservedContext) Done() <-chan struct{} {
	ctx.once.Do(func() { close(ctx.doneCalled) })
	return ctx.Context.Done()
}

func TestDelayedBufferCloseWaitsForCanceledGateWaitAndDoesNotPoisonPeers(t *testing.T) {
	rows := []Value{retryTestRow(101), retryTestRow(102)}
	var opens int
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		return &trackedBufferTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	value, err := tableBuffer([]Value{TableValue(source), delayedBufferOptions(t, 1)}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	buffered, _ := value.Table()
	closing, err := buffered.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	closingIterator, ok := delayedBufferUnder(closing)
	if !ok {
		t.Fatalf("iterator type=%T, want *delayedBufferIterator", closing)
	}
	gate := closingIterator.state.gate
	<-gate // Hold the shared gate so this iterator waits inside Next.

	host, cancel := context.WithCancel(context.Background())
	observedHost := &delayedBufferObservedContext{Context: host, doneCalled: make(chan struct{})}
	nextDone := make(chan error, 1)
	go func() {
		_, rowOK, nextErr := closing.Next(NewEvaluationContextWithContext(observedHost))
		if rowOK || !errors.Is(nextErr, context.Canceled) {
			nextDone <- fmt.Errorf("Next=(ok=%t, err=%v), want context.Canceled", rowOK, nextErr)
			return
		}
		nextDone <- nil
	}()
	// Done is consulted only after Next owns nextMu and starts waiting for gate.
	<-observedHost.doneCalled
	closeStarted := make(chan struct{})
	closeDone := make(chan error, 1)
	go func() {
		close(closeStarted)
		closeDone <- closing.Close()
	}()
	<-closeStarted
	cancel()
	if err := <-nextDone; err != nil {
		t.Fatal(err)
	}
	if err := <-closeDone; err != nil {
		t.Fatalf("Close after canceled gate wait: %v", err)
	}
	if err := closing.Close(); err != nil {
		t.Fatalf("repeated Close: %v", err)
	}
	if _, rowOK, nextErr := closing.Next(NewEvaluationContext()); rowOK || nextErr != nil {
		t.Fatalf("Next after Close=(ok=%t, err=%v), want clean closed state", rowOK, nextErr)
	}

	gate <- struct{}{}
	peer, err := buffered.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for {
		_, rowOK, nextErr := peer.Next(NewEvaluationContext())
		if nextErr != nil {
			t.Fatalf("peer Next after another iterator Close: %v", nextErr)
		}
		if !rowOK {
			break
		}
		count++
	}
	if count != len(rows) {
		t.Fatalf("peer rows=%d, want %d", count, len(rows))
	}
	if opens != 1 {
		t.Fatalf("source factory calls=%d, want one successful peer materialization", opens)
	}
}

func TestDelayedBufferGateCancellationContentionPreservesSharedToken(t *testing.T) {
	rows := []Value{retryTestRow(201), retryTestRow(202), retryTestRow(203)}
	var opens int
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		return &trackedBufferTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	value, err := tableBuffer([]Value{TableValue(source), delayedBufferOptions(t, 1)}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	buffered, _ := value.Table()

	const readers = 32
	const canceledReaders = readers / 2
	iterators := make([]TableRowIterator, readers)
	contexts := make([]*delayedBufferObservedContext, readers)
	cancels := make([]context.CancelFunc, readers)
	for i := 0; i < readers; i++ {
		iterators[i], err = buffered.Iterate()
		if err != nil {
			t.Fatalf("create reader %d: %v", i, err)
		}
		host, cancel := context.WithCancel(context.Background())
		contexts[i] = &delayedBufferObservedContext{Context: host, doneCalled: make(chan struct{})}
		cancels[i] = cancel
	}
	firstReader, ok := delayedBufferUnder(iterators[0])
	if !ok {
		t.Fatalf("reader 0 iterator type=%T, want *delayedBufferIterator", iterators[0])
	}
	gate := firstReader.state.gate
	<-gate // Hold the gate until every reader has entered the wait path.

	results := make(chan error, readers)
	var wg sync.WaitGroup
	for i, iterator := range iterators {
		wg.Add(1)
		go func(index int, current TableRowIterator) {
			defer wg.Done()
			count := 0
			for {
				_, ok, nextErr := current.Next(NewEvaluationContextWithContext(contexts[index]))
				if nextErr != nil {
					if index < canceledReaders && errors.Is(nextErr, context.Canceled) {
						results <- nil
						return
					}
					results <- fmt.Errorf("reader %d Next: %w", index, nextErr)
					return
				}
				if !ok {
					break
				}
				count++
			}
			if index < canceledReaders {
				results <- fmt.Errorf("reader %d unexpectedly completed after cancellation", index)
				return
			}
			if count != len(rows) {
				results <- fmt.Errorf("reader %d rows=%d, want %d", index, count, len(rows))
				return
			}
			results <- nil
		}(i, iterator)
	}
	for i := range contexts {
		<-contexts[i].doneCalled
	}
	for i := 0; i < canceledReaders; i++ {
		cancels[i]()
	}
	for i := 0; i < canceledReaders; i++ {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	gate <- struct{}{}
	for i := canceledReaders; i < readers; i++ {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	wg.Wait()
	for _, cancel := range cancels {
		cancel()
	}
	if opens != 1 {
		t.Fatalf("source factory calls=%d, want one shared materialization", opens)
	}
	if len(gate) != 1 {
		t.Fatalf("shared gate token count=%d, want exactly one", len(gate))
	}
}

func TestTableBufferDelayedInvocationsOwnIndependentSharedState(t *testing.T) {
	rows := []Value{retryTestRow(301), retryTestRow(302)}
	var opens int
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		return &trackedBufferTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	firstValue, err := tableBuffer([]Value{TableValue(source), delayedBufferOptions(t, 1)}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	secondValue, err := tableBuffer([]Value{TableValue(source), delayedBufferOptions(t, 1)}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	first, _ := firstValue.Table()
	second, _ := secondValue.Table()

	for name, table := range map[string]*Table{"first": first, "second": second} {
		count, countErr := table.CountRows(NewEvaluationContext())
		if countErr != nil || count != int64(len(rows)) {
			t.Fatalf("%s delayed buffer count=%d err=%v, want %d", name, count, countErr, len(rows))
		}
	}
	if opens != 2 {
		t.Fatalf("source factory calls=%d, want one independent materialization per Table.Buffer invocation", opens)
	}
}

type delayedBufferCanceledCloseIterator struct {
	closeErr error
	entered  chan struct{}
	closed   int
}

func (it *delayedBufferCanceledCloseIterator) Next(context *EvaluationContext) (Value, bool, error) {
	close(it.entered)
	<-context.HostContext().Done()
	return Value{}, false, context.HostContext().Err()
}

func (it *delayedBufferCanceledCloseIterator) Close() error {
	it.closed++
	return it.closeErr
}

func (it *delayedBufferCanceledCloseIterator) tableIteratorCleanupPending() bool { return false }

func TestTableBufferDelayedCancellationWithCloseErrorRemainsRetryable(t *testing.T) {
	closeErr := errors.New("canceled delayed buffer source close failed")
	first := &delayedBufferCanceledCloseIterator{closeErr: closeErr, entered: make(chan struct{})}
	rows := []Value{retryTestRow(401), retryTestRow(402)}
	opens := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		if opens == 1 {
			return first, nil
		}
		return &trackedBufferTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	value, err := tableBuffer([]Value{TableValue(source), delayedBufferOptions(t, 1)}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	buffered, _ := value.Table()

	iterator, err := buffered.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	host, cancel := context.WithCancel(context.Background())
	nextDone := make(chan error, 1)
	go func() {
		_, rowOK, nextErr := iterator.Next(NewEvaluationContextWithContext(host))
		if rowOK || !errors.Is(nextErr, context.Canceled) || !errors.Is(nextErr, closeErr) {
			nextDone <- fmt.Errorf("canceled materialization Next=(ok=%t, err=%v), want cancellation and source close error", rowOK, nextErr)
			return
		}
		nextDone <- nil
	}()
	<-first.entered
	cancel()
	if nextErr := <-nextDone; nextErr != nil {
		t.Fatal(nextErr)
	}
	if first.closed != 1 {
		t.Fatalf("canceled source Close calls=%d, want exactly one", first.closed)
	}

	count := 0
	for {
		_, ok, nextErr := iterator.Next(NewEvaluationContext())
		if nextErr != nil {
			t.Fatalf("retry Next: %v", nextErr)
		}
		if !ok {
			break
		}
		count++
	}
	if count != len(rows) {
		t.Fatalf("retry row count=%d, want %d", count, len(rows))
	}
	if opens != 2 {
		t.Fatalf("source factory calls=%d, want canceled attempt plus successful retry", opens)
	}
	count = 0
	cached, err := buffered.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	for {
		_, ok, nextErr := cached.Next(NewEvaluationContext())
		if nextErr != nil {
			t.Fatalf("cached snapshot Next: %v", nextErr)
		}
		if !ok {
			break
		}
		count++
	}
	if count != len(rows) || opens != 2 {
		t.Fatalf("cached row count=%d opens=%d, want %d rows without reopening", count, opens, len(rows))
	}
}

type delayedBufferCancelAfterEOFIterator struct {
	rows   []Value
	index  int
	cancel context.CancelFunc
	closed int
}

func (it *delayedBufferCancelAfterEOFIterator) Next(_ *EvaluationContext) (Value, bool, error) {
	if it.index < len(it.rows) {
		row := it.rows[it.index]
		it.index++
		return row, true, nil
	}
	it.cancel()
	return Value{}, false, nil
}

func (it *delayedBufferCancelAfterEOFIterator) Close() error {
	it.closed++
	return nil
}

func (it *delayedBufferCancelAfterEOFIterator) tableIteratorCleanupPending() bool { return false }

func TestTableBufferDelayedSnapshotSurvivesCancellationAtFirstRead(t *testing.T) {
	rows := []Value{retryTestRow(501), retryTestRow(502), retryTestRow(503)}
	host, cancel := context.WithCancel(context.Background())
	sourceIterator := &delayedBufferCancelAfterEOFIterator{rows: rows, cancel: cancel}
	opens := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		return sourceIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	value, err := tableBuffer([]Value{TableValue(source), delayedBufferOptions(t, 1)}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	buffered, _ := value.Table()
	iterator, err := buffered.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	_, ok, firstErr := iterator.Next(NewEvaluationContextWithContext(host))
	if ok || !errors.Is(firstErr, context.Canceled) {
		t.Fatalf("first Next=(ok=%t, err=%v), want canceled read after successful materialization", ok, firstErr)
	}
	if opens != 1 || sourceIterator.closed != 1 {
		t.Fatalf("after snapshot publication factory opens=%d source closes=%d, want 1 each", opens, sourceIterator.closed)
	}

	count := 0
	for {
		_, rowOK, nextErr := iterator.Next(NewEvaluationContext())
		if nextErr != nil {
			t.Fatalf("retry Next: %v", nextErr)
		}
		if !rowOK {
			break
		}
		count++
	}
	if count != len(rows) {
		t.Fatalf("resumed snapshot rows=%d, want %d", count, len(rows))
	}
	if opens != 1 || sourceIterator.closed != 1 {
		t.Fatalf("retry rematerialized source: opens=%d closes=%d, want 1 each", opens, sourceIterator.closed)
	}

	cached, err := buffered.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	count = 0
	for {
		_, rowOK, nextErr := cached.Next(NewEvaluationContext())
		if nextErr != nil {
			t.Fatalf("cached snapshot Next: %v", nextErr)
		}
		if !rowOK {
			break
		}
		count++
	}
	if count != len(rows) || opens != 1 {
		t.Fatalf("second reader rows=%d opens=%d, want %d rows and one source open", count, opens, len(rows))
	}
}

func TestTableBufferDelayedConcurrentReadersShareSingleMaterialization(t *testing.T) {
	rows := []Value{retryTestRow(701), retryTestRow(702), retryTestRow(703)}
	var opensMu sync.Mutex
	opens := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opensMu.Lock()
		opens++
		opensMu.Unlock()
		return &trackedBufferTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	value, err := tableBuffer([]Value{TableValue(source), delayedBufferOptions(t, 1)}, NewEvaluationContext())
	if err != nil {
		t.Fatalf("delayed Table.Buffer: %v", err)
	}
	buffered, ok := value.Table()
	if !ok || buffered == nil {
		t.Fatal("delayed Table.Buffer did not return a table")
	}
	first, err := buffered.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	second, err := buffered.Iterate()
	if err != nil {
		_ = first.Close()
		t.Fatal(err)
	}
	defer first.Close()
	defer second.Close()

	start := make(chan struct{})
	type readResult struct {
		row Value
		ok bool
		err error
	}
	results := make(chan readResult, 2)
	var readers sync.WaitGroup
	readers.Add(2)
	for _, iterator := range []TableRowIterator{first, second} {
		go func(iterator TableRowIterator) {
			defer readers.Done()
			<-start
			row, ok, err := iterator.Next(NewEvaluationContext())
			results <- readResult{row: row, ok: ok, err: err}
		}(iterator)
	}
	close(start)
	readers.Wait()
	close(results)
	for result := range results {
		if result.err != nil || !result.ok {
			t.Fatalf("concurrent first read=(row=%v, ok=%t, err=%v), want one row", result.row, result.ok, result.err)
		}
		if got, want := result.row.String(), rows[0].String(); got != want {
			t.Fatalf("concurrent reader first row = %s, want %s", got, want)
		}
	}
	opensMu.Lock()
	gotOpens := opens
	opensMu.Unlock()
	if gotOpens != 1 {
		t.Fatalf("source iterator opened %d times, want exactly one shared materialization", gotOpens)
	}
}

type delayedBufferCancelAtEOFAfterRowsIterator struct {
	rows   []Value
	index  int
	cancel context.CancelFunc
	closed int
}

func (it *delayedBufferCancelAtEOFAfterRowsIterator) Next(_ *EvaluationContext) (Value, bool, error) {
	if it.index < len(it.rows) {
		row := it.rows[it.index]
		it.index++
		return row, true, nil
	}
	it.cancel()
	return Value{}, false, nil
}

func (it *delayedBufferCancelAtEOFAfterRowsIterator) Close() error {
	it.closed++
	return nil
}

func (it *delayedBufferCancelAtEOFAfterRowsIterator) tableIteratorCleanupPending() bool { return false }

// A consumer can be canceled more than once after the shared snapshot has
// already been published. Neither cancellation may discard the snapshot or
// advance the consumer's snapshot cursor.
func TestTableBufferDelayedPublishedSnapshotSurvivesRepeatedConsumerCancellation(t *testing.T) {
	rows := []Value{retryTestRow(601), retryTestRow(602), retryTestRow(603)}
	firstHost, cancelFirst := context.WithCancel(context.Background())
	sourceIterator := &delayedBufferCancelAtEOFAfterRowsIterator{
		rows: rows, cancel: cancelFirst,
	}
	opens := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		return sourceIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	value, err := tableBuffer([]Value{TableValue(source), delayedBufferOptions(t, 1)}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	buffered, _ := value.Table()
	iterator, err := buffered.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	if _, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(firstHost)); ok || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("first Next=(ok=%t, err=%v), want cancellation after snapshot publication", ok, nextErr)
	}
	if opens != 1 || sourceIterator.closed != 1 {
		t.Fatalf("after publication opens=%d source closes=%d, want one each", opens, sourceIterator.closed)
	}

	secondHost, cancelSecond := context.WithCancel(context.Background())
	cancelSecond()
	if _, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(secondHost)); ok || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("second Next=(ok=%t, err=%v), want pre-canceled consumer context", ok, nextErr)
	}

	count := 0
	for {
		_, ok, nextErr := iterator.Next(NewEvaluationContext())
		if nextErr != nil {
			t.Fatalf("resumed Next: %v", nextErr)
		}
		if !ok {
			break
		}
		count++
	}
	if count != len(rows) {
		t.Fatalf("resumed rows=%d, want %d; cancellation advanced or discarded the snapshot cursor", count, len(rows))
	}
	if opens != 1 || sourceIterator.closed != 1 {
		t.Fatalf("resuming published snapshot reopened source: opens=%d closes=%d, want one each", opens, sourceIterator.closed)
	}

	independent, err := buffered.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	independentCount := 0
	for {
		_, ok, nextErr := independent.Next(NewEvaluationContext())
		if nextErr != nil {
			t.Fatalf("independent reader Next: %v", nextErr)
		}
		if !ok {
			break
		}
		independentCount++
	}
	if independentCount != len(rows) || opens != 1 {
		t.Fatalf("independent reader rows=%d opens=%d, want %d rows with one source open", independentCount, opens, len(rows))
	}
}

// A canceled reader waiting behind an active materializer must not consume
// the gate token or prevent a later reader from publishing the shared snapshot.
func TestTableBufferDelayedCanceledGateWaiterLeavesGateAvailable(t *testing.T) {
	rows := []Value{retryTestRow(801), retryTestRow(802)}
	opens := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		return &trackedBufferTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	value, err := tableBuffer([]Value{TableValue(source), delayedBufferOptions(t, 1)}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	buffered, _ := value.Table()
	iterator, err := buffered.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	validated, ok := iterator.(*validatingTableIterator)
	if !ok {
		t.Fatalf("iterator type = %T, want validating table iterator", iterator)
	}
	delayed, ok := validated.inner.(*delayedBufferIterator)
	if !ok || delayed.state == nil {
		t.Fatalf("inner iterator type/state = %T/%v, want delayed buffer iterator with state", validated.inner, delayed)
	}

	// Simulate another reader currently owning the shared materialization gate.
	<-delayed.state.gate
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, rowOK, nextErr := iterator.Next(NewEvaluationContextWithContext(cancelled)); rowOK || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("canceled gate waiter Next=(ok=%t, err=%v), want context.Canceled", rowOK, nextErr)
	}
	// Restore the simulated owner's token and prove the canceled waiter did
	// not leave the gate unavailable or corrupt the shared publication state.
	delayed.state.gate <- struct{}{}
	if _, rowOK, nextErr := iterator.Next(NewEvaluationContext()); nextErr != nil || !rowOK {
		t.Fatalf("reader after canceled wait Next=(ok=%t, err=%v), want first row", rowOK, nextErr)
	}
	if opens != 1 || delayed.state.snapshot == nil {
		t.Fatalf("source opens=%d snapshot=%v, want one open and published snapshot", opens, delayed.state.snapshot != nil)
	}
}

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


// delayedBufferCloseRetryIterator models a child whose first Close fails
// while cleanup remains pending, then succeeds on the next attempt.
type delayedBufferCloseRetryIterator struct {
	closeCalls int
	pending    bool
}

func (it *delayedBufferCloseRetryIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *delayedBufferCloseRetryIterator) Close() error {
	it.closeCalls++
	if it.closeCalls == 1 {
		it.pending = true
		return errors.New("temporary delayed-buffer child close failure")
	}
	it.pending = false
	return nil
}

func (it *delayedBufferCloseRetryIterator) tableIteratorCleanupPending() bool {
	return it.pending
}

func TestTableBufferDelayedCloseRetriesPendingChildCleanup(t *testing.T) {
	inner := &delayedBufferCloseRetryIterator{}
	reader := &delayedBufferIterator{
		state: newDelayedBufferState(),
		inner: inner,
	}

	if err := reader.Close(); err == nil {
		t.Fatal("first Close succeeded, want child cleanup failure")
	}
	if !reader.closed {
		t.Fatal("reader remains open after Close attempt")
	}
	if reader.inner != inner {
		t.Fatal("reader discarded child with pending cleanup")
	}
	if !reader.tableIteratorCleanupPending() {
		t.Fatal("reader did not report pending child cleanup")
	}

	if err := reader.Close(); err != nil {
		t.Fatalf("retry Close: %v", err)
	}
	if reader.inner != nil {
		t.Fatal("reader retained child after successful cleanup retry")
	}
	if reader.tableIteratorCleanupPending() {
		t.Fatal("reader still reports pending cleanup after successful retry")
	}
	if inner.closeCalls != 2 {
		t.Fatalf("child Close calls=%d, want 2", inner.closeCalls)
	}
	if err := reader.Close(); err != nil {
		t.Fatalf("repeated Close after cleanup: %v", err)
	}
	if inner.closeCalls != 2 {
		t.Fatalf("repeated Close invoked child again: calls=%d, want 2", inner.closeCalls)
	}
}
