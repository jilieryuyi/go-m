package runtime

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestNestedRecordListConcurrentAccessSharesSingleEvaluation(t *testing.T) {
	const callers = 12
	started := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseNow := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releaseNow)
	var evaluations int32
	item := NewThunk(func(*EvaluationContext) (Value, error) {
		if atomic.AddInt32(&evaluations, 1) == 1 {
			close(started)
		}
		<-release
		return NumberFromInt64(276), nil
	})
	list := lazyListValue([]*Thunk{item})
	record := lazyRecordValue([]LazyRecordField{{
		Name: "Rows",
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return list, nil
		}),
	}})

	type result struct {
		value Value
		err   error
	}
	results := make(chan result, callers)
	registered := make(chan struct{}, callers)
	var ready sync.WaitGroup
	ready.Add(callers)
	var start sync.WaitGroup
	start.Add(1)
	for i := 0; i < callers; i++ {
		host := &afterFuncObservedContext{Context: context.Background(), registered: make(chan struct{})}
		go func(ctx *afterFuncObservedContext) {
			ready.Done()
			start.Wait()
			evalContext := NewEvaluationContextWithContext(ctx)
			rows, found, err := record.FieldWithContext("Rows", evalContext)
			if err == nil && !found {
				err = ErrUnknownBinding
			}
			var value Value
			if err == nil {
				value, err = rows.ListItem(evalContext, 0)
			}
			results <- result{value: value, err: err}
		}(host)
		go func(ctx *afterFuncObservedContext) {
			select {
			case <-ctx.registered:
				registered <- struct{}{}
			case <-release:
			}
		}(host)
	}
	ready.Wait()
	start.Done()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("nested list item evaluator did not start")
	}
	for i := 0; i < callers-1; i++ {
		select {
		case <-registered:
		case <-time.After(time.Second):
			t.Fatal("caller did not register its cancellation wake-up hook")
		}
	}
	releaseNow()
	for i := 0; i < callers; i++ {
		select {
		case got := <-results:
			if got.err != nil || got.value.String() != "276" {
				t.Fatalf("caller %d got (%v, %v), want (276, nil)", i, got.value, got.err)
			}
		case <-time.After(time.Second):
			t.Fatalf("caller %d blocked in nested container access", i)
		}
	}
	if got := atomic.LoadInt32(&evaluations); got != 1 {
		t.Fatalf("nested list item evaluations = %d, want exactly one", got)
	}
}

func TestEvaluationContextDetectsCycleAcrossThunkRecordAndList(t *testing.T) {
	var outer *Thunk
	inner := NewThunk(func(context *EvaluationContext) (Value, error) {
		return outer.Force(context)
	})
	rows := lazyListValue([]*Thunk{inner})
	record := lazyRecordValue([]LazyRecordField{{
		Name: "Rows",
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return rows, nil
		}),
	}})
	outer = NewThunk(func(context *EvaluationContext) (Value, error) {
		value, found, err := record.FieldWithContext("Rows", context)
		if err != nil {
			return Value{}, err
		}
		if !found {
			return Value{}, ErrUnknownBinding
		}
		return value.ListItem(context, 0)
	})

	_, err := outer.Force(NewEvaluationContext())
	if err != ErrCyclicThunk {
		t.Fatalf("mixed thunk/record/list cycle error = %v, want ErrCyclicThunk", err)
	}
}

func TestNestedContainerCanceledWaitersDoNotBlockHealthyRetry(t *testing.T) {
	const canceledWaiters = 5
	const healthyWaiters = 5
	started := make(chan struct{})
	release := make(chan struct{})
	var evaluations int32
	item := NewThunk(func(context *EvaluationContext) (Value, error) {
		attempt := atomic.AddInt32(&evaluations, 1)
		if attempt == 1 {
			close(started)
			<-release
			if err := context.HostContext().Err(); err != nil {
				return Value{}, err
			}
		}
		return NumberFromInt64(278), nil
	})
	list := lazyListValue([]*Thunk{item})
	record := lazyRecordValue([]LazyRecordField{{
		Name: "Rows",
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return list, nil
		}),
	}})
	read := func(context *EvaluationContext) (Value, error) {
		rows, found, err := record.FieldWithContext("Rows", context)
		if err != nil {
			return Value{}, err
		}
		if !found {
			return Value{}, ErrUnknownBinding
		}
		return rows.ListItem(context, 0)
	}

	ownerHost, cancelOwner := context.WithCancel(context.Background())
	ownerResult := make(chan error, 1)
	go func() {
		_, err := read(NewEvaluationContextWithContext(ownerHost))
		ownerResult <- err
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("nested evaluator did not start")
	}

	type waiterResult struct {
		value Value
		err   error
	}
	waiters := make([]*afterFuncObservedContext, canceledWaiters+healthyWaiters)
	waiterCancels := make([]context.CancelFunc, len(waiters))
	results := make([]chan waiterResult, len(waiters))
	registered := make(chan struct{}, len(waiters))
	for i := range waiters {
		waiterContext, cancelWaiter := context.WithCancel(context.Background())
		waiterCancels[i] = cancelWaiter
		waiters[i] = &afterFuncObservedContext{Context: waiterContext, registered: make(chan struct{})}
		results[i] = make(chan waiterResult, 1)
		go func(index int, host *afterFuncObservedContext) {
			value, err := read(NewEvaluationContextWithContext(host))
			results[index] <- waiterResult{value: value, err: err}
		}(i, waiters[i])
		go func(host *afterFuncObservedContext) {
			<-host.registered
			registered <- struct{}{}
		}(waiters[i])
	}
	for range waiters {
		select {
		case <-registered:
		case <-time.After(time.Second):
			t.Fatal("nested waiter did not enter the thunk wait path")
		}
	}

	for i := 0; i < canceledWaiters; i++ {
		waiterCancels[i]()
	}
	for i := 0; i < canceledWaiters; i++ {
		select {
		case got := <-results[i]:
			if got.err != context.Canceled {
				t.Fatalf("canceled waiter %d error = %v, want context.Canceled", i, got.err)
			}
		case <-time.After(time.Second):
			t.Fatalf("canceled waiter %d did not return promptly", i)
		}
	}

	cancelOwner()
	close(release)
	select {
	case err := <-ownerResult:
		if err != context.Canceled {
			t.Fatalf("owner error = %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("canceled owner did not return")
	}
	for i := canceledWaiters; i < len(waiters); i++ {
		select {
		case got := <-results[i]:
			if got.err != nil || got.value.String() != "278" {
				t.Fatalf("healthy waiter %d got (%v, %v), want (278, nil)", i, got.value, got.err)
			}
		case <-time.After(time.Second):
			t.Fatalf("healthy waiter %d was blocked by canceled owner", i)
		}
	}
	if got := atomic.LoadInt32(&evaluations); got != 2 {
		t.Fatalf("nested evaluator attempts = %d, want 2", got)
	}
}
