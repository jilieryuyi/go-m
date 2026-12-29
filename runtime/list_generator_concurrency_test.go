package runtime

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type generatorObservedContext struct {
	context.Context
	registered chan struct{}
	once       sync.Once
	proxy      afterFuncDoneProxy
}

func (c *generatorObservedContext) Done() <-chan struct{} { return c.proxy.channel(c.Context) }

func (c *generatorObservedContext) AfterFunc(callback func()) func() bool {
	stop := context.AfterFunc(c.Context, callback)
	c.once.Do(func() { close(c.registered) })
	return stop
}

func TestListGeneratorCachedReadsDoNotWaitForProducer(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index == 0 {
			return NumberFromInt64(10), true, nil
		}
		close(entered)
		<-release
		return NumberFromInt64(20), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}
	if _, err := list.ListItem(nil, 0); err != nil {
		t.Fatal(err)
	}

	produced := make(chan error, 1)
	go func() {
		_, err := list.ListItem(nil, 1)
		produced <- err
	}()
	<-entered

	cached := make(chan error, 1)
	go func() {
		item, err := list.ListItem(nil, 0)
		if err == nil && item.String() != "10" {
			err = errors.New("cached item changed")
		}
		cached <- err
	}()
	select {
	case err := <-cached:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("cached read blocked behind producer callback")
	}

	close(release)
	if err := <-produced; err != nil {
		t.Fatal(err)
	}
}

func TestListGeneratorWaiterCanCancelIndependently(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		close(entered)
		<-release
		return NumberFromInt64(index), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}

	producerResult := make(chan error, 1)
	go func() {
		_, err := list.ListItem(NewEvaluationContext(), 0)
		producerResult <- err
	}()
	<-entered

	base, cancel := context.WithCancel(context.Background())
	observed := &generatorObservedContext{Context: base, registered: make(chan struct{})}
	waiterResult := make(chan error, 1)
	go func() {
		_, err := list.ListItem(NewEvaluationContextWithContext(observed), 1)
		waiterResult <- err
	}()
	select {
	case <-observed.registered:
	case <-time.After(time.Second):
		close(release)
		t.Fatal("waiter did not register its cancellation wake-up")
	}
	cancel()
	select {
	case err := <-waiterResult:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("waiter error = %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		close(release)
		t.Fatal("canceled waiter remained blocked")
	}

	close(release)
	if err := <-producerResult; err != nil {
		t.Fatalf("producer error = %v", err)
	}
}

func TestListGeneratorConcurrentRequestsProduceEachIndexOnce(t *testing.T) {
	var calls atomic.Int64
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls.Add(1)
		time.Sleep(time.Millisecond)
		return NumberFromInt64(index * 2), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}

	const workers = 32
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			item, err := list.ListItem(nil, 7)
			if err == nil && item.String() != "14" {
				err = errors.New("unexpected generated value")
			}
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := calls.Load(); got != 8 {
		t.Fatalf("producer calls = %d, want 8 (indices 0 through 7)", got)
	}
}

func BenchmarkListGeneratorCachedParallel(b *testing.B) {
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		return NumberFromInt64(index), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}
	if _, err := list.ListItem(nil, 255); err != nil {
		b.Fatal(err)
	}

	var cursor atomic.Uint64
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		// EvaluationContext is scoped to this worker, not shared across
		// independent goroutines.
		context := NewEvaluationContext()
		for pb.Next() {
			index := int64(cursor.Add(1) & 255)
			if _, err := list.ListItem(context, index); err != nil {
				b.Fatal(err)
			}
		}
	})
}


func TestListGeneratorCanceledCallerCannotReadCachedItem(t *testing.T) {
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index > 0 {
			return Value{}, false, nil
		}
		return NumberFromInt64(314), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}
	if item, err := list.ListItem(NewEvaluationContext(), 0); err != nil || item.String() != "314" {
		t.Fatalf("populate cache = (%v, %v), want (314, nil)", item, err)
	}

	host, cancel := context.WithCancel(context.Background())
	cancel()
	item, err := list.ListItem(NewEvaluationContextWithContext(host), 0)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled cached read = (%v, %v), want context.Canceled", item, err)
	}
	if item.IsValid() {
		t.Fatalf("canceled cached read returned value %v", item)
	}
}

func TestListGeneratorCanceledCallerCannotReadMemoizedFailure(t *testing.T) {
	permanentErr := ErrTypeMismatch
	var calls atomic.Int32
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, _ int64) (Value, bool, error) {
		calls.Add(1)
		return Value{}, false, permanentErr
	}
	list := Value{kind: KindList, listGenerator: generator}
	if _, err := list.ListItem(NewEvaluationContext(), 0); !errors.Is(err, permanentErr) {
		t.Fatalf("initial read error = %v, want %v", err, permanentErr)
	}

	host, cancel := context.WithCancel(context.Background())
	cancel()
	item, err := list.ListItem(NewEvaluationContextWithContext(host), 0)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled cached failure read = (%v, %v), want context.Canceled", item, err)
	}
	if item.IsValid() {
		t.Fatalf("canceled cached failure read returned value %v", item)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("producer calls = %d, want one memoized failure", got)
	}
	if _, err := list.ListItem(NewEvaluationContext(), 0); !errors.Is(err, permanentErr) {
		t.Fatalf("healthy cached failure read = %v, want %v", err, permanentErr)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("producer calls after healthy cached read = %d, want one", got)
	}
}
