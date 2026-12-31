package runtime

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)


type observedAfterFuncContext struct {
	context.Context
	registrations atomic.Int32
	callbacks     atomic.Int32
	stopCalls     atomic.Int32
	proxy         afterFuncDoneProxy
}

func (c *observedAfterFuncContext) Done() <-chan struct{} { return c.proxy.channel(c.Context) }

func (c *observedAfterFuncContext) AfterFunc(fn func()) func() bool {
	c.registrations.Add(1)
	stop := context.AfterFunc(c.Context, func() {
		fn()
		c.callbacks.Add(1)
	})
	return func() bool {
		// Count only the registrations this stop function actually won. A
		// registration whose callback already started resolves through the
		// callback, and stop then returns false.
		if !stop() {
			return false
		}
		c.stopCalls.Add(1)
		return true
	}
}

func TestNestedLazyRecordConcurrentFieldDemandEvaluatesOnce(t *testing.T) {
	var outerCalls, fieldCalls atomic.Int32
	entered := make(chan struct{})
	release := make(chan struct{})
	inner := lazyRecordValue([]LazyRecordField{
		{Name: "value", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			fieldCalls.Add(1)
			close(entered)
			<-release
			return NumberFromInt64(73), nil
		})},
	})
	outer := lazyRecordValue([]LazyRecordField{
		{Name: "nested", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			outerCalls.Add(1)
			return inner, nil
		})},
	})
	nested, found, err := outer.FieldWithContext("nested", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("outer field: found=%v err=%v", found, err)
	}

	const workers = 24
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			value, found, err := nested.FieldWithContext("value", NewEvaluationContext())
			if err == nil && (!found || value.String() != "73") {
				err = ErrTypeMismatch
			}
			errs <- err
		}()
	}
	select {
	case <-entered:
	case <-time.After(time.Second):
		close(release)
		t.Fatal("nested field evaluator did not start")
	}
	close(release)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := outerCalls.Load(); got != 1 {
		t.Fatalf("outer thunk calls = %d, want 1", got)
	}
	if got := fieldCalls.Load(); got != 1 {
		t.Fatalf("nested field thunk calls = %d, want 1", got)
	}
}

func TestNestedLazyListConcurrentItemDemandGeneratesPrefixOnce(t *testing.T) {
	var outerCalls, generated atomic.Int32
	listGenerator := &listGeneratorData{}
	listGenerator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		generated.Add(1)
		time.Sleep(time.Millisecond)
		if index >= 8 {
			return Value{}, false, nil
		}
		return NumberFromInt64(index * 3), true, nil
	}
	nested := lazyRecordValue([]LazyRecordField{
		{Name: "items", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			outerCalls.Add(1)
			return Value{kind: KindList, listGenerator: listGenerator}, nil
		})},
	})
	items, found, err := nested.FieldWithContext("items", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("nested list field: found=%v err=%v", found, err)
	}

	const workers = 32
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			item, err := items.ListItem(NewEvaluationContext(), 7)
			if err == nil && item.String() != "21" {
				err = ErrTypeMismatch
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
	if got := outerCalls.Load(); got != 1 {
		t.Fatalf("outer list thunk calls = %d, want 1", got)
	}
	if got := generated.Load(); got != 8 {
		t.Fatalf("nested list generated items = %d, want exactly the prefix 0..7", got)
	}
}


func TestNestedLazyFieldCanceledOwnerAllowsLiveWaiterTakeover(t *testing.T) {
	var calls atomic.Int32
	entered := make(chan struct{})
	record := lazyRecordValue([]LazyRecordField{
		{Name: "value", Thunk: NewThunk(func(eval *EvaluationContext) (Value, error) {
			if calls.Add(1) == 1 {
				close(entered)
				<-eval.HostContext().Done()
				return Value{}, eval.HostContext().Err()
			}
			return NumberFromInt64(91), nil
		})},
	})

	ownerCtx, cancelOwner := context.WithCancel(context.Background())
	ownerResult := make(chan error, 1)
	go func() {
		value, found, err := record.FieldWithContext("value", NewEvaluationContextWithContext(ownerCtx))
		if err == nil && (!found || value.String() != "91") {
			err = ErrTypeMismatch
		}
		ownerResult <- err
	}()

	select {
	case <-entered:
	case <-time.After(time.Second):
		cancelOwner()
		t.Fatal("nested lazy field evaluator did not start")
	}

	waiterResult := make(chan error, 1)
	go func() {
		value, found, err := record.FieldWithContext("value", NewEvaluationContext())
		if err == nil && (!found || value.String() != "91") {
			err = ErrTypeMismatch
		}
		waiterResult <- err
	}()

	cancelOwner()
	if err := <-ownerResult; !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled owner error = %v, want context.Canceled", err)
	}
	if err := <-waiterResult; err != nil {
		t.Fatalf("live waiter did not take over nested field evaluation: %v", err)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("nested field evaluator calls = %d, want canceled attempt plus one takeover", got)
	}
}


func TestNestedLazyCanceledOwnerAllowsManyWaitersToShareTakeover(t *testing.T) {
	const waiters = 24
	var calls atomic.Int32
	firstEntered := make(chan struct{})
	secondEntered := make(chan struct{})
	releaseSecond := make(chan struct{})

	record := lazyRecordValue([]LazyRecordField{
		{Name: "value", Thunk: NewThunk(func(eval *EvaluationContext) (Value, error) {
			switch calls.Add(1) {
			case 1:
				close(firstEntered)
				<-eval.HostContext().Done()
				return Value{}, eval.HostContext().Err()
			case 2:
				close(secondEntered)
				<-releaseSecond
				return NumberFromInt64(144), nil
			default:
				return Value{}, errors.New("unexpected duplicate takeover evaluation")
			}
		})},
	})

	ownerCtx, cancelOwner := context.WithCancel(context.Background())
	ownerResult := make(chan error, 1)
	go func() {
		_, _, err := record.FieldWithContext("value", NewEvaluationContextWithContext(ownerCtx))
		ownerResult <- err
	}()
	select {
	case <-firstEntered:
	case <-time.After(time.Second):
		cancelOwner()
		t.Fatal("initial evaluator did not start")
	}

	started := make(chan struct{}, waiters)
	results := make(chan error, waiters)
	var wg sync.WaitGroup
	for i := 0; i < waiters; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			started <- struct{}{}
			value, found, err := record.FieldWithContext("value", NewEvaluationContext())
			if err == nil && (!found || value.String() != "144") {
				err = ErrTypeMismatch
			}
			results <- err
		}()
	}
	for i := 0; i < waiters; i++ {
		select {
		case <-started:
		case <-time.After(time.Second):
			cancelOwner()
			close(releaseSecond)
			t.Fatal("waiter did not start")
		}
	}

	cancelOwner()
	if err := <-ownerResult; !errors.Is(err, context.Canceled) {
		close(releaseSecond)
		t.Fatalf("owner error = %v, want context.Canceled", err)
	}
	select {
	case <-secondEntered:
	case <-time.After(time.Second):
		close(releaseSecond)
		t.Fatal("no waiter took over the canceled evaluation")
	}

	// Keep the replacement evaluator blocked while all other waiters contend
	// for the same in-flight thunk.
	close(releaseSecond)
	wg.Wait()
	close(results)
	for err := range results {
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("evaluator calls = %d, want exactly 2 (canceled owner + shared takeover)", got)
	}
}

func TestNestedLazyRepeatedCanceledOwnersRemainRetryable(t *testing.T) {
	const canceledOwners = 3
	var calls atomic.Int32
	entered := make(chan struct{}, canceledOwners)
	record := lazyRecordValue([]LazyRecordField{
		{Name: "value", Thunk: NewThunk(func(eval *EvaluationContext) (Value, error) {
			n := calls.Add(1)
			if n <= canceledOwners {
				entered <- struct{}{}
				<-eval.HostContext().Done()
				return Value{}, eval.HostContext().Err()
			}
			return NumberFromInt64(233), nil
		})},
	})

	for attempt := 1; attempt <= canceledOwners; attempt++ {
		ctx, cancel := context.WithCancel(context.Background())
		result := make(chan error, 1)
		go func() {
			_, _, err := record.FieldWithContext("value", NewEvaluationContextWithContext(ctx))
			result <- err
		}()
		select {
		case <-entered:
		case <-time.After(time.Second):
			cancel()
			t.Fatalf("attempt %d did not enter evaluator", attempt)
		}
		cancel()
		if err := <-result; !errors.Is(err, context.Canceled) {
			t.Fatalf("attempt %d error = %v, want context.Canceled", attempt, err)
		}
		cancel()
	}

	value, found, err := record.FieldWithContext("value", NewEvaluationContext())
	if err != nil || !found || value.String() != "233" {
		t.Fatalf("final retry: value=%v found=%v err=%v", value, found, err)
	}
	if got := calls.Load(); got != canceledOwners+1 {
		t.Fatalf("evaluator calls = %d, want %d", got, canceledOwners+1)
	}
}


func TestThunkWaitingCallerCancellationDoesNotCancelOwner(t *testing.T) {
	ownerEntered := make(chan struct{})
	releaseOwner := make(chan struct{})
	var calls atomic.Int32
	thunk := NewThunk(func(*EvaluationContext) (Value, error) {
		calls.Add(1)
		close(ownerEntered)
		<-releaseOwner
		return NumberFromInt64(377), nil
	})

	ownerResult := make(chan error, 1)
	go func() {
		value, err := thunk.Force(NewEvaluationContext())
		if err == nil && value.String() != "377" {
			err = ErrTypeMismatch
		}
		ownerResult <- err
	}()
	select {
	case <-ownerEntered:
	case <-time.After(time.Second):
		t.Fatal("owner evaluator did not start")
	}

	waiterCtx, cancelWaiter := context.WithCancel(context.Background())
	waiterResult := make(chan error, 1)
	go func() {
		_, err := thunk.Force(NewEvaluationContextWithContext(waiterCtx))
		waiterResult <- err
	}()

	cancelWaiter()
	select {
	case err := <-waiterResult:
		if !errors.Is(err, context.Canceled) {
			close(releaseOwner)
			t.Fatalf("waiter error = %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		close(releaseOwner)
		t.Fatal("canceled waiter remained blocked behind owner")
	}

	close(releaseOwner)
	if err := <-ownerResult; err != nil {
		t.Fatalf("live owner was affected by waiter cancellation: %v", err)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("evaluator calls = %d, want 1", got)
	}
}

func TestThunkPanicIsRecoveredAndMemoized(t *testing.T) {
	var calls atomic.Int32
	thunk := NewThunk(func(*EvaluationContext) (Value, error) {
		calls.Add(1)
		panic("extension panic")
	})

	_, firstErr := thunk.Force(NewEvaluationContext())
	if firstErr == nil || firstErr.Error() != "thunk evaluator panic: extension panic" {
		t.Fatalf("first panic error = %v", firstErr)
	}
	_, secondErr := thunk.Force(NewEvaluationContext())
	if secondErr == nil || secondErr.Error() != firstErr.Error() {
		t.Fatalf("memoized panic error = %v, want %v", secondErr, firstErr)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("panic evaluator calls = %d, want 1", got)
	}
}


func TestThunkWaitersWithDifferentDeadlinesAreIsolated(t *testing.T) {
	ownerEntered := make(chan struct{})
	releaseOwner := make(chan struct{})
	var calls atomic.Int32
	thunk := NewThunk(func(*EvaluationContext) (Value, error) {
		calls.Add(1)
		close(ownerEntered)
		<-releaseOwner
		return NumberFromInt64(610), nil
	})

	ownerResult := make(chan error, 1)
	go func() {
		value, err := thunk.Force(NewEvaluationContext())
		if err == nil && value.String() != "610" {
			err = ErrTypeMismatch
		}
		ownerResult <- err
	}()
	select {
	case <-ownerEntered:
	case <-time.After(time.Second):
		t.Fatal("owner evaluator did not start")
	}

	shortCtx, cancelShort := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancelShort()
	shortResult := make(chan error, 1)
	go func() {
		_, err := thunk.Force(NewEvaluationContextWithContext(shortCtx))
		shortResult <- err
	}()

	longCtx, cancelLong := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancelLong()
	longResult := make(chan error, 1)
	go func() {
		value, err := thunk.Force(NewEvaluationContextWithContext(longCtx))
		if err == nil && value.String() != "610" {
			err = ErrTypeMismatch
		}
		longResult <- err
	}()

	select {
	case err := <-shortResult:
		if !errors.Is(err, context.DeadlineExceeded) {
			close(releaseOwner)
			t.Fatalf("short-deadline waiter error = %v, want context.DeadlineExceeded", err)
		}
	case <-time.After(time.Second):
		close(releaseOwner)
		t.Fatal("short-deadline waiter did not leave the condition wait")
	}

	close(releaseOwner)
	if err := <-ownerResult; err != nil {
		t.Fatalf("owner failed after short waiter deadline: %v", err)
	}
	if err := <-longResult; err != nil {
		t.Fatalf("long-deadline waiter was affected by short waiter: %v", err)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("evaluator calls = %d, want 1", got)
	}
}

func TestThunkCancellationWinsOverConcurrentEvaluatorPanic(t *testing.T) {
	var calls atomic.Int32
	panicEntered := make(chan struct{})
	releasePanic := make(chan struct{})
	thunk := NewThunk(func(*EvaluationContext) (Value, error) {
		if calls.Add(1) == 1 {
			close(panicEntered)
			<-releasePanic
			panic("late extension panic")
		}
		return NumberFromInt64(987), nil
	})

	ownerCtx, cancelOwner := context.WithCancel(context.Background())
	ownerResult := make(chan error, 1)
	go func() {
		_, err := thunk.Force(NewEvaluationContextWithContext(ownerCtx))
		ownerResult <- err
	}()
	select {
	case <-panicEntered:
	case <-time.After(time.Second):
		cancelOwner()
		t.Fatal("panic-producing evaluator did not start")
	}

	// Cancellation is established before the evaluator is allowed to panic.
	// Force rechecks the owner context under the publication lock, so the
	// context-scoped failure wins and the thunk remains retryable.
	cancelOwner()
	close(releasePanic)
	if err := <-ownerResult; !errors.Is(err, context.Canceled) {
		t.Fatalf("owner result = %v, want context.Canceled to win publication", err)
	}

	value, err := thunk.Force(NewEvaluationContext())
	if err != nil || value.String() != "987" {
		t.Fatalf("retry after canceled panic: value=%v err=%v", value, err)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("evaluator calls = %d, want canceled panic attempt plus successful retry", got)
	}
}

func TestThunkManyCanceledWaitersStopCancellationCallbacks(t *testing.T) {
	const waiters = 48
	ownerEntered := make(chan struct{})
	releaseOwner := make(chan struct{})
	var calls atomic.Int32
	thunk := NewThunk(func(*EvaluationContext) (Value, error) {
		calls.Add(1)
		close(ownerEntered)
		<-releaseOwner
		return NumberFromInt64(2048), nil
	})

	ownerResult := make(chan error, 1)
	go func() {
		_, err := thunk.Force(NewEvaluationContext())
		ownerResult <- err
	}()
	select {
	case <-ownerEntered:
	case <-time.After(time.Second):
		t.Fatal("owner evaluator did not start")
	}

	contexts := make([]*observedAfterFuncContext, waiters)
	cancels := make([]context.CancelFunc, waiters)
	results := make(chan error, waiters)
	for i := 0; i < waiters; i++ {
		base, cancel := context.WithCancel(context.Background())
		contexts[i] = &observedAfterFuncContext{Context: base}
		cancels[i] = cancel
		go func(ctx context.Context) {
			_, err := thunk.Force(NewEvaluationContextWithContext(ctx))
			results <- err
		}(contexts[i])
	}

	deadline := time.Now().Add(2 * time.Second)
	for {
		registered := 0
		for _, ctx := range contexts {
			if ctx.registrations.Load() >= 1 {
				registered++
			}
		}
		if registered == waiters {
			break
		}
		if time.Now().After(deadline) {
			close(releaseOwner)
			for _, cancel := range cancels {
				cancel()
			}
			t.Fatalf("only %d/%d waiters registered cancellation callbacks", registered, waiters)
		}
		time.Sleep(time.Millisecond)
	}

	for _, cancel := range cancels {
		cancel()
	}
	for i := 0; i < waiters; i++ {
		select {
		case err := <-results:
			if !errors.Is(err, context.Canceled) {
				close(releaseOwner)
				t.Fatalf("waiter error = %v, want context.Canceled", err)
			}
		case <-time.After(2 * time.Second):
			close(releaseOwner)
			t.Fatal("canceled waiter did not finish")
		}
	}

	// The wait loop registers one AfterFunc per iteration and always stops it
	// afterwards. context.AfterFunc resolves each registration exactly once:
	// either the stop function wins, or the cancellation callback runs. One
	// waiter's callback broadcasts the shared condition variable and wakes every
	// other waiter, which then re-registers, so the iteration count per waiter is
	// unbounded. What must never happen is a registration that resolves neither
	// way, i.e. a callback still parked on the thunk condition variable.
	leakDeadline := time.Now().Add(2 * time.Second)
	for {
		resolved := 0
		for _, ctx := range contexts {
			registrations := ctx.registrations.Load()
			if registrations >= 1 && registrations == ctx.stopCalls.Load()+ctx.callbacks.Load() {
				resolved++
			}
		}
		if resolved == waiters {
			break
		}
		if time.Now().After(leakDeadline) {
			close(releaseOwner)
			for i, ctx := range contexts {
				t.Logf("waiter %d registrations = %d stops = %d callbacks = %d",
					i, ctx.registrations.Load(), ctx.stopCalls.Load(), ctx.callbacks.Load())
			}
			t.Fatalf("only %d/%d waiters resolved every cancellation registration", resolved, waiters)
		}
		time.Sleep(time.Millisecond)
	}

	close(releaseOwner)
	if err := <-ownerResult; err != nil {
		t.Fatalf("owner failed after all waiters canceled: %v", err)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("evaluator calls = %d, want 1", got)
	}
}
