package runtime

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// afterFuncDoneProxy supplies a Done channel that is distinct from the
// embedded parent's own channel. context.AfterFunc first tries parentCancelCtx,
// which compares the parent's Done channel by identity and returns before
// reaching the afterFuncer branch; a distinct proxy channel defeats that fast
// path so a context double's AfterFunc method is really consulted.
type afterFuncDoneProxy struct {
	init   sync.Once
	closed sync.Once
	done   chan struct{}
}

func (p *afterFuncDoneProxy) channel(parent context.Context) <-chan struct{} {
	p.init.Do(func() {
		p.done = make(chan struct{})
		if parent == nil {
			p.close()
			return
		}
		stop := context.AfterFunc(parent, p.close)
		// A parent that was already canceled may still lose the race to stop();
		// close here only when stop reports the callback never ran, so exactly
		// one closer wins even when the parent's Err is already non-nil.
		if parent.Err() != nil && stop() {
			p.close()
		}
	})
	return p.done
}

func (p *afterFuncDoneProxy) close() { p.closed.Do(func() { close(p.done) }) }

// afterFuncObservedContext signals when a Force caller has registered the
// cancellation wake-up used while waiting for another goroutine's evaluation.
type afterFuncObservedContext struct {
	context.Context
	registered chan struct{}
	once       sync.Once
	proxy      afterFuncDoneProxy
}

func newAfterFuncObservedContext(parent context.Context) *afterFuncObservedContext {
	return &afterFuncObservedContext{Context: parent, registered: make(chan struct{})}
}

func (c *afterFuncObservedContext) Done() <-chan struct{} { return c.proxy.channel(c.Context) }

func (c *afterFuncObservedContext) AfterFunc(callback func()) func() bool {
	stop := context.AfterFunc(c.Context, callback)
	c.once.Do(func() { close(c.registered) })
	return stop
}

func TestThunkEvaluatesLazilyAndMemoizesValue(t *testing.T) {
	var calls int32
	thunk := NewThunk(func(*EvaluationContext) (Value, error) {
		atomic.AddInt32(&calls, 1)
		return TextValue("computed"), nil
	})
	if got := atomic.LoadInt32(&calls); got != 0 {
		t.Fatalf("evaluator ran before force: %d", got)
	}
	for i := 0; i < 2; i++ {
		value, err := thunk.Force(nil)
		if err != nil || value.String() != "\"computed\"" {
			t.Fatalf("Force() = %v, %v", value, err)
		}
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("evaluator calls = %d, want 1", got)
	}
}

func TestThunkMemoizesErrors(t *testing.T) {
	want := errors.New("source failed")
	var calls int32
	thunk := NewThunk(func(*EvaluationContext) (Value, error) {
		atomic.AddInt32(&calls, 1)
		return Value{}, want
	})
	for i := 0; i < 2; i++ {
		_, err := thunk.Force(nil)
		if !errors.Is(err, want) {
			t.Fatalf("Force() error = %v, want %v", err, want)
		}
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("evaluator calls = %d, want 1", got)
	}
}

func TestThunkDetectsRecursiveEvaluation(t *testing.T) {
	var thunk *Thunk
	thunk = NewThunk(func(context *EvaluationContext) (Value, error) {
		return thunk.Force(context)
	})
	_, err := thunk.Force(nil)
	if !errors.Is(err, ErrCyclicThunk) {
		t.Fatalf("Force() error = %v, want ErrCyclicThunk", err)
	}
}

func TestThunkConcurrentForceEvaluatesOnce(t *testing.T) {
	var calls int32
	start := make(chan struct{})
	entered := make(chan struct{})
	thunk := NewThunk(func(*EvaluationContext) (Value, error) {
		atomic.AddInt32(&calls, 1)
		close(entered)
		<-start
		return NumberFromInt64(42), nil
	})
	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			value, err := thunk.Force(nil)
			if err == nil && value.String() != "42" {
				err = errors.New("unexpected forced value")
			}
			errs <- err
		}()
	}
	<-entered
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("evaluator calls = %d, want 1", got)
	}
}

func TestThunkRecoversEvaluatorPanic(t *testing.T) {
	thunk := NewThunk(func(*EvaluationContext) (Value, error) {
		panic("boom")
	})
	_, err := thunk.Force(nil)
	if err == nil {
		t.Fatal("expected panic to become an error")
	}
	if _, again := thunk.Force(nil); again == nil || again.Error() != err.Error() {
		t.Fatalf("panic error was not memoized: first=%v second=%v", err, again)
	}
}

func TestThunkRejectsNilEvaluator(t *testing.T) {
	thunk := NewThunk(nil)
	_, err := thunk.Force(nil)
	if !errors.Is(err, ErrInvalidThunk) {
		t.Fatalf("Force() error = %v, want ErrInvalidThunk", err)
	}
}

func TestThunkRetriesContextScopedFailures(t *testing.T) {
	tests := []struct {
		name string
		firstContext func() *EvaluationContext
		charge func(*EvaluationContext) error
		// canceledOwner marks the case whose host context is already canceled.
		// Force rejects that context before it reaches the evaluator, so the
		// restricted attempt runs no evaluator call at all.
		canceledOwner bool
	}{
		{
			name: "byte budget",
			firstContext: func() *EvaluationContext { return NewEvaluationContextWithLimits(nil, 10, 1) },
			charge: func(ctx *EvaluationContext) error { return ctx.consumeBytes(2) },
		},
		{
			name: "row budget",
			firstContext: func() *EvaluationContext { return NewEvaluationContextWithLimits(nil, 1, 128) },
			charge: func(ctx *EvaluationContext) error { return ctx.consumeRows(2) },
		},
		{
			name: "work budget",
			firstContext: func() *EvaluationContext {
				return NewEvaluationContextWithExecutionLimitsAndWork(nil, 10, 128, 10, 1)
			},
			charge: func(ctx *EvaluationContext) error { return ctx.consumeWorkAndBytes(2, 0) },
		},
		{
			name: "depth budget",
			firstContext: func() *EvaluationContext {
				ctx := NewEvaluationContext()
				ctx.maxDepth = 1
				return ctx
			},
			charge: func(ctx *EvaluationContext) error {
				_, err := ctx.enterEvaluationDepth()
				if err != nil { return err }
				_, err = ctx.enterEvaluationDepth()
				return err
			},
		},
		{
			name: "cancellation",
			firstContext: func() *EvaluationContext {
				host, cancel := context.WithCancel(context.Background())
				cancel()
				return NewEvaluationContextWithContext(host)
			},
			charge: func(ctx *EvaluationContext) error { return ctx.HostContext().Err() },
			canceledOwner: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var calls int32
			thunk := NewThunk(func(ctx *EvaluationContext) (Value, error) {
				atomic.AddInt32(&calls, 1)
				if err := test.charge(ctx); err != nil { return Value{}, err }
				return NumberFromInt64(42), nil
			})
			if _, err := thunk.Force(test.firstContext()); err == nil {
				t.Fatal("first Force should fail in its restricted context")
			} else if test.name == "byte budget" && !errors.Is(err, ErrEvaluationByteLimit) {
				t.Fatalf("first error = %v, want byte budget", err)
			} else if test.name == "row budget" && !errors.Is(err, ErrEvaluationRowLimit) {
				t.Fatalf("first error = %v, want row budget", err)
			} else if test.name == "work budget" && !errors.Is(err, ErrEvaluationWorkLimit) {
				t.Fatalf("first error = %v, want work budget", err)
			} else if test.name == "depth budget" && !errors.Is(err, ErrEvaluationDepthLimit) {
				t.Fatalf("first error = %v, want depth budget", err)
			} else if test.name == "cancellation" && !errors.Is(err, context.Canceled) {
				t.Fatalf("first error = %v, want cancellation", err)
			}
			value, err := thunk.Force(NewEvaluationContextWithLimits(nil, 10, 128))
			if err != nil || value.String() != "42" {
				t.Fatalf("retry Force() = %v, %v; want 42", value, err)
			}
			wantCalls := int32(2)
			if test.canceledOwner {
				// The already-canceled host context short-circuits Force before
				// it invokes the evaluator, so only the retry ran one.
				wantCalls = 1
			}
			if got := atomic.LoadInt32(&calls); got != wantCalls {
				t.Fatalf("evaluator calls = %d, want %d", got, wantCalls)
			}
			// Successful retry is memoized normally.
			if _, err := thunk.Force(nil); err != nil { t.Fatal(err) }
			if got := atomic.LoadInt32(&calls); got != wantCalls {
				t.Fatalf("memoized evaluator calls = %d, want %d", got, wantCalls)
			}
		})
	}
}


func TestThunkConcurrentWaitHonorsCallerCancellation(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	thunk := NewThunk(func(*EvaluationContext) (Value, error) {
		close(started)
		<-release
		return NumberFromInt64(42), nil
	})

	ownerResult := make(chan error, 1)
	go func() {
		value, err := thunk.Force(NewEvaluationContext())
		if err == nil && value.String() != "42" {
			err = errors.New("owner received unexpected value")
		}
		ownerResult <- err
	}()
	<-started

	host, cancel := context.WithCancel(context.Background())
	observedHost := newAfterFuncObservedContext(host)
	waiterContext := NewEvaluationContextWithContext(observedHost)
	waiterResult := make(chan error, 1)
	go func() {
		_, err := thunk.Force(waiterContext)
		waiterResult <- err
	}()

	// Synchronize on registration immediately before the condition wait.
	<-observedHost.registered
	cancel()
	select {
	case err := <-waiterResult:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("waiter error = %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("canceled waiter remained blocked behind active thunk evaluation")
	}

	close(release)
	select {
	case err := <-ownerResult:
		if err != nil {
			t.Fatalf("owner Force() error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("owner did not complete after release")
	}

	value, err := thunk.Force(NewEvaluationContext())
	if err != nil || value.String() != "42" {
		t.Fatalf("memoized Force() = %v, %v; want 42", value, err)
	}
}


func TestThunkWaiterTakesOverAfterTransientOwnerFailure(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var calls int32
	thunk := NewThunk(func(*EvaluationContext) (Value, error) {
		call := atomic.AddInt32(&calls, 1)
		if call == 1 {
			close(started)
			<-release
			return Value{}, ErrEvaluationByteLimit
		}
		return NumberFromInt64(84), nil
	})

	ownerResult := make(chan error, 1)
	go func() {
		_, err := thunk.Force(NewEvaluationContext())
		ownerResult <- err
	}()
	<-started

	waiterHost := &afterFuncObservedContext{Context: context.Background(), registered: make(chan struct{})}
	waiterResult := make(chan struct {
		value Value
		err error
	}, 1)
	go func() {
		value, err := thunk.Force(NewEvaluationContextWithContext(waiterHost))
		waiterResult <- struct {
			value Value
			err error
		}{value: value, err: err}
	}()
	// The waiter is now on the condition-variable path, not merely scheduled.
	<-waiterHost.registered
	close(release)

	select {
	case err := <-ownerResult:
		if !errors.Is(err, ErrEvaluationByteLimit) {
			t.Fatalf("owner error = %v, want ErrEvaluationByteLimit", err)
		}
	case <-time.After(time.Second):
		t.Fatal("owner did not return after release")
	}
	select {
	case result := <-waiterResult:
		if result.err != nil || result.value.String() != "84" {
			t.Fatalf("waiter Force() = %v, %v; want 84", result.value, result.err)
		}
	case <-time.After(time.Second):
		t.Fatal("waiter did not take over after transient owner failure")
	}
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Fatalf("evaluator calls = %d, want 2", got)
	}
}


func TestThunkWaiterTakesOverAfterOwnerCancellation(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	ownerHost, cancelOwner := context.WithCancel(context.Background())
	defer cancelOwner()
	var calls int32
	thunk := NewThunk(func(ctx *EvaluationContext) (Value, error) {
		call := atomic.AddInt32(&calls, 1)
		if call == 1 {
			close(started)
			<-release
			return Value{}, ctx.HostContext().Err()
		}
		return NumberFromInt64(126), nil
	})

	ownerResult := make(chan error, 1)
	go func() {
		_, err := thunk.Force(NewEvaluationContextWithContext(ownerHost))
		ownerResult <- err
	}()
	<-started

	waiterHost := &afterFuncObservedContext{Context: context.Background(), registered: make(chan struct{})}
	waiterResult := make(chan struct {
		value Value
		err   error
	}, 1)
	go func() {
		value, err := thunk.Force(NewEvaluationContextWithContext(waiterHost))
		waiterResult <- struct {
			value Value
			err   error
		}{value: value, err: err}
	}()

	// Synchronize on the wait registration rather than a scheduler-dependent sleep.
	<-waiterHost.registered
	cancelOwner()
	close(release)

	select {
	case err := <-ownerResult:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("owner error = %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("canceled owner did not return after release")
	}
	select {
	case result := <-waiterResult:
		if result.err != nil || result.value.String() != "126" {
			t.Fatalf("waiter Force() = %v, %v; want 126", result.value, result.err)
		}
	case <-time.After(time.Second):
		t.Fatal("healthy waiter did not take over after owner cancellation")
	}
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Fatalf("evaluator calls = %d, want 2", got)
	}
	value, err := thunk.Force(NewEvaluationContext())
	if err != nil || value.String() != "126" {
		t.Fatalf("memoized Force() = %v, %v; want 126", value, err)
	}
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Fatalf("memoized evaluator calls = %d, want 2", got)
	}
}


func TestThunkMultipleWaitersShareTakeoverResult(t *testing.T) {
	const waiters = 12
	started := make(chan struct{})
	release := make(chan struct{})
	var calls int32
	thunk := NewThunk(func(*EvaluationContext) (Value, error) {
		call := atomic.AddInt32(&calls, 1)
		if call == 1 {
			close(started)
			<-release
			return Value{}, ErrEvaluationByteLimit
		}
		return NumberFromInt64(267), nil
	})

	type result struct {
		value Value
		err   error
	}
	ownerResult := make(chan error, 1)
	go func() {
		_, err := thunk.Force(NewEvaluationContext())
		ownerResult <- err
	}()
	<-started

	registered := make(chan struct{}, waiters)
	results := make(chan result, waiters)
	for i := 0; i < waiters; i++ {
		host := &afterFuncObservedContext{
			Context: context.Background(),
			registered: make(chan struct{}),
		}
		go func(ctx *afterFuncObservedContext) {
			value, err := thunk.Force(NewEvaluationContextWithContext(ctx))
			results <- result{value: value, err: err}
		}(host)
		go func(ctx *afterFuncObservedContext) {
			<-ctx.registered
			registered <- struct{}{}
		}(host)
	}

	// Every independent caller has registered its cancellation wake-up while
	// the owner is still inside the evaluator. Releasing now exercises a real
	// multi-waiter broadcast, not merely a burst of goroutine scheduling.
	for i := 0; i < waiters; i++ {
		select {
		case <-registered:
		case <-time.After(time.Second):
			t.Fatal("waiter did not reach the condition-variable wait path")
		}
	}
	close(release)

	select {
	case err := <-ownerResult:
		if !errors.Is(err, ErrEvaluationByteLimit) {
			t.Fatalf("owner error = %v, want ErrEvaluationByteLimit", err)
		}
	case <-time.After(time.Second):
		t.Fatal("owner did not return after transient failure")
	}

	for i := 0; i < waiters; i++ {
		select {
		case got := <-results:
			if got.err != nil || got.value.String() != "267" {
				t.Fatalf("waiter result = %v, %v; want 267", got.value, got.err)
			}
		case <-time.After(time.Second):
			t.Fatalf("waiter %d did not receive the shared takeover result", i)
		}
	}
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Fatalf("evaluator calls = %d, want exactly 2 (one failed owner and one takeover)", got)
	}
	value, err := thunk.Force(NewEvaluationContext())
	if err != nil || value.String() != "267" {
		t.Fatalf("memoized Force() = %v, %v; want 267", value, err)
	}
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Fatalf("memoized evaluator calls = %d, want 2", got)
	}
}


func TestThunkMultipleWaitersShareRecoveredPanic(t *testing.T) {
	const waiters = 12
	started := make(chan struct{})
	release := make(chan struct{})
	var calls int32
	thunk := NewThunk(func(*EvaluationContext) (Value, error) {
		atomic.AddInt32(&calls, 1)
		close(started)
		<-release
		panic("shared evaluator panic")
	})

	type result struct {
		value Value
		err   error
	}
	ownerResult := make(chan error, 1)
	go func() {
		_, err := thunk.Force(NewEvaluationContext())
		ownerResult <- err
	}()
	<-started

	registered := make(chan struct{}, waiters)
	results := make(chan result, waiters)
	for i := 0; i < waiters; i++ {
		host := &afterFuncObservedContext{Context: context.Background(), registered: make(chan struct{})}
		go func(ctx *afterFuncObservedContext) {
			value, err := thunk.Force(NewEvaluationContextWithContext(ctx))
			results <- result{value: value, err: err}
		}(host)
		go func(ctx *afterFuncObservedContext) {
			<-ctx.registered
			registered <- struct{}{}
		}(host)
	}
	for i := 0; i < waiters; i++ {
		select {
		case <-registered:
		case <-time.After(time.Second):
			t.Fatal("waiter did not reach the condition-variable wait path")
		}
	}
	close(release)

	var ownerErr error
	select {
	case ownerErr = <-ownerResult:
		if ownerErr == nil || ownerErr.Error() != "thunk evaluator panic: shared evaluator panic" {
			t.Fatalf("owner error = %v, want recovered evaluator panic", ownerErr)
		}
	case <-time.After(time.Second):
		t.Fatal("owner did not return after evaluator panic")
	}
	for i := 0; i < waiters; i++ {
		select {
		case got := <-results:
			if got.err != ownerErr {
				t.Fatalf("waiter %d error = %v (%p), want shared memoized error %v (%p)", i, got.err, got.err, ownerErr, ownerErr)
			}
			if got.value.IsValid() {
				t.Fatalf("waiter %d value = %v, want zero value on failure", i, got.value)
			}
		case <-time.After(time.Second):
			t.Fatalf("waiter %d did not receive the recovered panic", i)
		}
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("evaluator calls = %d, want 1; panic must be memoized, not retried", got)
	}
	_, again := thunk.Force(NewEvaluationContext())
	if again != ownerErr {
		t.Fatalf("subsequent error = %v (%p), want memoized error %v (%p)", again, again, ownerErr, ownerErr)
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("evaluator calls after memoized Force = %d, want 1", got)
	}
}


func TestThunkCanceledWaitersDoNotBlockHealthyTakeover(t *testing.T) {
	const (
		waiters = 12
		canceledWaiters = waiters / 2
	)
	started := make(chan struct{})
	release := make(chan struct{})
	var calls int32
	thunk := NewThunk(func(*EvaluationContext) (Value, error) {
		if atomic.AddInt32(&calls, 1) == 1 {
			close(started)
			<-release
			return Value{}, ErrEvaluationDepthLimit
		}
		return NumberFromInt64(269), nil
	})

	type result struct {
		value Value
		err   error
	}
	ownerResult := make(chan error, 1)
	go func() {
		_, err := thunk.Force(NewEvaluationContext())
		ownerResult <- err
	}()
	<-started

	registered := make(chan struct{}, waiters)
	results := make([]chan result, waiters)
	cancels := make([]context.CancelFunc, waiters)
	for i := 0; i < waiters; i++ {
		base, cancel := context.WithCancel(context.Background())
		cancels[i] = cancel
		host := &afterFuncObservedContext{Context: base, registered: make(chan struct{})}
		results[i] = make(chan result, 1)
		go func(ch chan result, ctx *afterFuncObservedContext) {
			value, err := thunk.Force(NewEvaluationContextWithContext(ctx))
			ch <- result{value: value, err: err}
		}(results[i], host)
		go func(ctx *afterFuncObservedContext) {
			<-ctx.registered
			registered <- struct{}{}
		}(host)
	}
	for i := 0; i < waiters; i++ {
		select {
		case <-registered:
		case <-time.After(time.Second):
			t.Fatal("waiter did not reach the condition-variable wait path")
		}
	}

	// Cancel half the callers while the owner is still evaluating. Their
	// cancellation must be isolated to those callers, not the shared thunk.
	for i := 0; i < canceledWaiters; i++ {
		cancels[i]()
	}
	for i := 0; i < canceledWaiters; i++ {
		select {
		case got := <-results[i]:
			if !errors.Is(got.err, context.Canceled) {
				t.Fatalf("canceled waiter %d error = %v, want context.Canceled", i, got.err)
			}
		case <-time.After(time.Second):
			t.Fatalf("canceled waiter %d did not return promptly", i)
		}
	}

	close(release)
	select {
	case err := <-ownerResult:
		if !errors.Is(err, ErrEvaluationDepthLimit) {
			t.Fatalf("owner error = %v, want ErrEvaluationDepthLimit", err)
		}
	case <-time.After(time.Second):
		t.Fatal("owner did not return after transient failure")
	}
	for i := canceledWaiters; i < waiters; i++ {
		select {
		case got := <-results[i]:
			if got.err != nil || got.value.String() != "269" {
				t.Fatalf("healthy waiter %d result = %v, %v; want 269", i, got.value, got.err)
			}
		case <-time.After(time.Second):
			t.Fatalf("healthy waiter %d did not receive takeover result", i)
		}
	}
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Fatalf("evaluator calls = %d, want one failed owner and one healthy takeover", got)
	}
	value, err := thunk.Force(NewEvaluationContext())
	if err != nil || value.String() != "269" {
		t.Fatalf("memoized Force() = %v, %v; want 269", value, err)
	}
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Fatalf("memoized evaluator calls = %d, want 2", got)
	}
	for _, cancel := range cancels {
		cancel()
	}
}


func TestThunkStateTransitionMatrix(t *testing.T) {
	permanentErr := errors.New("permanent source failure")
	tests := []struct {
		name       string
		firstErr   error
		// panicMessage marks the case whose evaluator panics. Force publishes
		// the recovered value as a permanent error rather than the sentinel
		// itself, so the expectation is matched by message.
		panicMessage string
		firstState thunkState
		firstCalls int32
		retry      bool
		finalState thunkState
		finalCalls int32
	}{
		{name: "success is memoized", firstState: thunkEvaluated, firstCalls: 1, finalState: thunkEvaluated, finalCalls: 1},
		{name: "permanent error is memoized", firstErr: permanentErr, firstState: thunkFailed, firstCalls: 1, finalState: thunkFailed, finalCalls: 1},
		{name: "panic becomes permanent error", panicMessage: "matrix panic", firstState: thunkFailed, firstCalls: 1, finalState: thunkFailed, finalCalls: 1},
		{name: "transient error returns to pending then succeeds", firstErr: ErrEvaluationByteLimit, firstState: thunkPending, firstCalls: 1, retry: true, finalState: thunkEvaluated, finalCalls: 2},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var calls int32
			evaluator := func(*EvaluationContext) (Value, error) {
				call := atomic.AddInt32(&calls, 1)
				switch test.name {
				case "success is memoized":
					return NumberFromInt64(270), nil
				case "permanent error is memoized":
					return Value{}, permanentErr
				case "panic becomes permanent error":
					panic("matrix panic")
				case "transient error returns to pending then succeeds":
					if call == 1 {
						return Value{}, ErrEvaluationByteLimit
					}
					return NumberFromInt64(271), nil
				default:
					return Value{}, errors.New("unknown test case")
				}
			}
			thunk := NewThunk(evaluator)
			if thunk.state != thunkPending {
				t.Fatalf("initial state = %v, want pending", thunk.state)
			}
			_, err := thunk.Force(NewEvaluationContext())
			// A thunk evaluator panic is published as a permanent error wrapping
			// the recovered value, so the expected error is matched by content.
			if test.panicMessage != "" {
				if err == nil || !strings.Contains(err.Error(), test.panicMessage) {
					t.Fatalf("first error = %v, want one mentioning %q", err, test.panicMessage)
				}
			} else if test.firstErr != nil && !errors.Is(err, test.firstErr) {
				t.Fatalf("first error = %v, want %v", err, test.firstErr)
			}
			if test.firstErr == nil && test.panicMessage == "" && err != nil {
				t.Fatalf("first Force error = %v", err)
			}
			thunk.mu.Lock()
			state := thunk.state
			thunk.mu.Unlock()
			if state != test.firstState {
				t.Fatalf("state after first Force = %v, want %v", state, test.firstState)
			}
			if got := atomic.LoadInt32(&calls); got != test.firstCalls {
				t.Fatalf("calls after first Force = %d, want %d", got, test.firstCalls)
			}
			if test.retry {
				value, retryErr := thunk.Force(NewEvaluationContext())
				if retryErr != nil || value.String() != "271" {
					t.Fatalf("retry Force() = %v, %v; want 271", value, retryErr)
				}
			} else {
				_, repeatedErr := thunk.Force(NewEvaluationContext())
				if (test.firstErr != nil || test.panicMessage != "") && repeatedErr != err {
					t.Fatalf("repeated error = %v, want identical memoized error %v", repeatedErr, err)
				}
			}
			thunk.mu.Lock()
			state = thunk.state
			thunk.mu.Unlock()
			if state != test.finalState {
				t.Fatalf("final state = %v, want %v", state, test.finalState)
			}
			if got := atomic.LoadInt32(&calls); got != test.finalCalls {
				t.Fatalf("final evaluator calls = %d, want %d", got, test.finalCalls)
			}
		})
	}
}


func TestThunkDoesNotCacheSuccessAfterOwnerCancellation(t *testing.T) {
	base, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	release := make(chan struct{})
	var calls int32
	thunk := NewThunk(func(*EvaluationContext) (Value, error) {
		call := atomic.AddInt32(&calls, 1)
		if call == 1 {
			close(started)
			<-release // Deliberately ignore cancellation, as an extension may.
			return NumberFromInt64(1), nil
		}
		return NumberFromInt64(2), nil
	})
	firstResult := make(chan error, 1)
	go func() {
		_, err := thunk.Force(NewEvaluationContextWithContext(base))
		firstResult <- err
	}()
	<-started
	cancel()
	close(release)
	select {
	case err := <-firstResult:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled owner error = %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("canceled owner did not return")
	}
	thunk.mu.Lock()
	state := thunk.state
	thunk.mu.Unlock()
	if state != thunkPending {
		t.Fatalf("state after canceled computation = %v, want pending", state)
	}
	value, err := thunk.Force(NewEvaluationContext())
	if err != nil || value.String() != "2" {
		t.Fatalf("healthy retry = %v, %v; want 2", value, err)
	}
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Fatalf("evaluator calls = %d, want 2", got)
	}
}


func TestThunkCanceledCallerDoesNotReadMemoizedValue(t *testing.T) {
	var calls int32
	thunk := NewThunk(func(*EvaluationContext) (Value, error) {
		atomic.AddInt32(&calls, 1)
		return NumberFromInt64(303), nil
	})
	if value, err := thunk.Force(NewEvaluationContext()); err != nil || value.String() != "303" {
		t.Fatalf("initial Force() = %v, %v; want 303", value, err)
	}
	host, cancel := context.WithCancel(context.Background())
	cancel()
	value, err := thunk.Force(NewEvaluationContextWithContext(host))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Force() with canceled caller = %v, %v; want context.Canceled", value, err)
	}
	if value.IsValid() {
		t.Fatalf("canceled caller received cached value %v, want zero value", value)
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("evaluator calls = %d, want cached evaluator to remain uncalled", got)
	}
}

func TestThunkCancellationOverridesEvaluatorErrorBeforePublication(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	permanentErr := errors.New("extension operation failed")
	ownerHost, cancel := context.WithCancel(context.Background())
	defer cancel()
	var calls int32
	thunk := NewThunk(func(*EvaluationContext) (Value, error) {
		if atomic.AddInt32(&calls, 1) == 1 {
			close(started)
			<-release
		}
		return Value{}, permanentErr
	})
	result := make(chan error, 1)
	go func() {
		_, err := thunk.Force(NewEvaluationContextWithContext(ownerHost))
		result <- err
	}()
	<-started
	cancel()
	close(release)
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("owner error = %v, want context.Canceled rather than evaluator error", err)
		}
	case <-time.After(time.Second):
		t.Fatal("canceled owner did not return")
	}
	thunk.mu.Lock()
	state := thunk.state
	thunk.mu.Unlock()
	if state != thunkPending {
		t.Fatalf("state after canceled evaluator error = %v, want pending", state)
	}
	value, err := thunk.Force(NewEvaluationContext())
	if !errors.Is(err, permanentErr) || value.IsValid() {
		t.Fatalf("healthy retry = %v, %v; want original evaluator error", value, err)
	}
}


func TestThunkCanceledCallerDoesNotReadMemoizedFailure(t *testing.T) {
	permanentErr := errors.New("memoized source failure")
	var calls int32
	thunk := NewThunk(func(*EvaluationContext) (Value, error) {
		atomic.AddInt32(&calls, 1)
		return Value{}, permanentErr
	})
	if _, err := thunk.Force(NewEvaluationContext()); !errors.Is(err, permanentErr) {
		t.Fatalf("initial Force() error = %v, want source failure", err)
	}

	host, cancel := context.WithCancel(context.Background())
	cancel()
	value, err := thunk.Force(NewEvaluationContextWithContext(host))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Force() with canceled caller = %v, %v; want context.Canceled", value, err)
	}
	if value.IsValid() {
		t.Fatalf("canceled caller received value %v, want zero value", value)
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("evaluator calls = %d, want memoized evaluator to remain uncalled", got)
	}
	_, repeatedErr := thunk.Force(NewEvaluationContext())
	if repeatedErr != permanentErr {
		t.Fatalf("healthy caller error = %v, want original memoized error %v", repeatedErr, permanentErr)
	}
}


func TestThunkDoesNotInheritCallbackCompletionDeferral(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	evaluation := NewEvaluationContextWithContext(host)
	calls := 0
	thunk := NewThunk(func(*EvaluationContext) (Value, error) {
		calls++
		cancel()
		return NumberFromInt64(41), nil
	})

	// The surrounding callback may commit its own result after cancellation,
	// but that permission must not let a nested lazy field publish its value.
	restore := evaluation.deferPostCancellationForCallback()
	value, err := thunk.Force(evaluation)
	restore()
	if !errors.Is(err, context.Canceled) || value.IsValid() {
		t.Fatalf("nested Force() = %v, %v; want cancellation and no value", value, err)
	}
	thunk.mu.Lock()
	state := thunk.state
	thunk.mu.Unlock()
	if state != thunkPending {
		t.Fatalf("thunk state after canceled nested evaluation = %v, want pending", state)
	}

	value, err = thunk.Force(NewEvaluationContext())
	if err != nil || value.String() != "41" {
		t.Fatalf("healthy retry = %v, %v; want 41", value, err)
	}
	if calls != 2 {
		t.Fatalf("thunk evaluator calls = %d, want 2", calls)
	}
}
