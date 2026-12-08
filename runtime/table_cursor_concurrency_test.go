package runtime

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type p10821ConcurrentFactoryIterator struct {
	index int
	rows []Value
}

func (it *p10821ConcurrentFactoryIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if context != nil {
		if err := context.HostContext().Err(); err != nil { return Value{}, false, err }
	}
	if it.index >= len(it.rows) { return Value{}, false, nil }
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}

func (it *p10821ConcurrentFactoryIterator) Close() error {
	it.rows = nil
	return nil
}

func TestLazyTableConcurrentIndependentCursors(t *testing.T) {
	const workers = 24
	const rowCount = 32
	var factoryCalls atomic.Int32
	var activeFactories atomic.Int32
	var maxConcurrentFactories atomic.Int32
	table, err := NewLazyTable([]TableColumn{{Name:"worker"}, {Name:"row"}}, func() (TableRowIterator, error) {
		active := activeFactories.Add(1)
		for {
			old := maxConcurrentFactories.Load()
			if active <= old || maxConcurrentFactories.CompareAndSwap(old, active) { break }
		}
		// Widen the factory overlap window so the test verifies concurrent-safe
		// invocation rather than merely concurrent cursor consumption.
		time.Sleep(time.Millisecond)
		activeFactories.Add(-1)
		factoryCalls.Add(1)
		rows := make([]Value, rowCount)
		for i := range rows {
			row, rowErr := RecordValue(
				RecordField{Name:"worker", Value:NumberFromInt64(int64(factoryCalls.Load()))},
				RecordField{Name:"row", Value:NumberFromInt64(int64(i))},
			)
			if rowErr != nil { return nil, rowErr }
			rows[i] = row
		}
		return &p10821ConcurrentFactoryIterator{rows:rows}, nil
	})
	if err != nil { t.Fatal(err) }

	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for worker := 0; worker < workers; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cursor, iterErr := table.Iterate()
			if iterErr != nil { errs <- iterErr; return }
			defer cursor.Close()
			for rowIndex := 0; rowIndex < rowCount; rowIndex++ {
				row, ok, nextErr := cursor.Next(NewEvaluationContext())
				if nextErr != nil { errs <- nextErr; return }
				if !ok { errs <- fmt.Errorf("cursor ended at row %d", rowIndex); return }
				value, found := row.Field("row")
				if !found || value.String() != fmt.Sprint(rowIndex) {
					errs <- fmt.Errorf("row %d = %v, found=%v", rowIndex, value, found)
					return
				}
			}
			if _, ok, nextErr := cursor.Next(NewEvaluationContext()); nextErr != nil || ok {
				errs <- fmt.Errorf("cursor EOF = (ok=%v, err=%v)", ok, nextErr)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs { if err != nil { t.Fatal(err) } }
	if got := factoryCalls.Load(); got != workers {
		t.Fatalf("factory calls=%d, want %d independent cursors", got, workers)
	}
	if got := maxConcurrentFactories.Load(); got < 2 {
		t.Fatalf("maximum overlapping factory calls=%d, want concurrent factory invocation", got)
	}
}

func TestDynamicListConcurrentIndependentIterators(t *testing.T) {
	const itemCount = 64
	var produced atomic.Int32
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index >= itemCount { return Value{}, false, nil }
		produced.Add(1)
		return NumberFromInt64(index * 3), true, nil
	}
	list := Value{kind:KindList, listGenerator:generator}

	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for worker := 0; worker < workers; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cursor, err := NewListIterator(list, NewEvaluationContext())
			if err != nil { errs <- err; return }
			defer cursor.Close()
			for index := int64(0); index < itemCount; index++ {
				item, ok, nextErr := cursor.Next()
				if nextErr != nil { errs <- nextErr; return }
				if !ok || item.String() != fmt.Sprint(index*3) {
					errs <- fmt.Errorf("item %d = (%v, %v), want %d", index, item, ok, index*3)
					return
				}
			}
			if _, ok, nextErr := cursor.Next(); nextErr != nil || ok {
				errs <- fmt.Errorf("iterator EOF = (ok=%v, err=%v)", ok, nextErr)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs { if err != nil { t.Fatal(err) } }
	if got := produced.Load(); got != itemCount {
		t.Fatalf("generator produced %d items, want exactly %d memoized indices", got, itemCount)
	}
}

func TestClosingOneDynamicListCursorDoesNotCancelAnother(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index == 0 && calls.Add(1) == 1 {
			close(started)
			<-release
		}
		if index >= 2 { return Value{}, false, nil }
		return NumberFromInt64(index + 10), true, nil
	}
	list := Value{kind:KindList, listGenerator:generator}
	first, err := NewListIterator(list, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	second, err := NewListIterator(list, NewEvaluationContext())
	if err != nil { t.Fatal(err) }

	firstResult := make(chan error, 1)
	go func() { _, _, nextErr := first.Next(); firstResult <- nextErr }()
	<-started
	secondResult := make(chan error, 1)
	go func() {
		item, ok, nextErr := second.Next()
		if nextErr == nil && (!ok || item.String() != "10") { nextErr = fmt.Errorf("second cursor first item=(%v,%v)", item, ok) }
		secondResult <- nextErr
	}()
	// The second cursor waits for the same in-flight generator request. Closing
	// the first cursor must release only its cursor state, not shared production.
	if err := first.Close(); err != nil { t.Fatal(err) }
	close(release)
	if err := <-firstResult; err != nil { t.Fatalf("first cursor result=%v", err) }
	if err := <-secondResult; err != nil { t.Fatalf("second cursor result=%v", err) }
	item, ok, err := second.Next()
	if err != nil || !ok || item.String() != "11" {
		t.Fatalf("second cursor second item=(%v,%v,%v), want (11,true,nil)", item, ok, err)
	}
	if err := second.Close(); err != nil { t.Fatal(err) }
	if calls.Load() != 2 { t.Fatalf("generator calls=%d, want 2 generated items", calls.Load()) }
}
