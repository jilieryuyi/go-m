package runtime

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestResourcePoolConcurrentAcquireSharesOneValue(t *testing.T) {
	pool := NewResourcePool()
	var creates, cleanups atomic.Int32
	start := make(chan struct{})
	var wg sync.WaitGroup
	leases := make([]*ResourceLease, 16)
	for i := range leases {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			lease, value, err := pool.Acquire(context.Background(), "database", func(context.Context) (any, func(context.Context) error, error) {
				creates.Add(1)
				return "shared-connection", func(context.Context) error { cleanups.Add(1); return nil }, nil
			})
			if err != nil { t.Errorf("Acquire: %v", err); return }
			if value != "shared-connection" { t.Errorf("value = %v", value) }
			leases[i] = lease
		}(i)
	}
	close(start)
	wg.Wait()
	if got := creates.Load(); got != 1 { t.Fatalf("factory calls = %d, want 1", got) }
	for _, lease := range leases {
		if err := lease.Release(context.Background()); err != nil { t.Fatal(err) }
	}
	if got := cleanups.Load(); got != 1 { t.Fatalf("cleanup calls = %d, want 1", got) }
	if got := pool.Stats().Entries; got != 0 { t.Fatalf("entries = %d, want 0", got) }
}


func TestResourcePoolFactoryPanicWakesWaiterAndAllowsRetry(t *testing.T) {
	pool := NewResourcePool()
	factoryStarted := make(chan struct{})
	allowPanic := make(chan struct{})
	firstResult := make(chan error, 1)
	waiterStarted := make(chan struct{})
	waiterResult := make(chan error, 1)
	var fallbackFactories atomic.Int32
	var cleanups atomic.Int32

	go func() {
		_, _, err := pool.Acquire(context.Background(), "panic-recovery", func(context.Context) (any, func(context.Context) error, error) {
			close(factoryStarted)
			<-allowPanic
			panic("intentional factory panic")
		})
		firstResult <- err
	}()
	<-factoryStarted

	go func() {
		close(waiterStarted)
		lease, value, err := pool.Acquire(context.Background(), "panic-recovery", func(context.Context) (any, func(context.Context) error, error) {
			fallbackFactories.Add(1)
			return "recovered", func(context.Context) error { cleanups.Add(1); return nil }, nil
		})
		if err == nil {
			if value != "recovered" { err = fmt.Errorf("waiter value = %v, want recovered", value) }
			if err != nil { _ = lease.Release(context.Background()) } else { err = lease.Release(context.Background()) }
		}
		waiterResult <- err
	}()
	<-waiterStarted
	// Keep the first factory in flight long enough for the same-key caller to
	// encounter the creating entry and wait on its change notification.
	time.Sleep(10 * time.Millisecond)
	close(allowPanic)

	if err := <-firstResult; err == nil || !strings.Contains(err.Error(), "resource factory panic: intentional factory panic") {
		t.Fatalf("first Acquire error = %v, want recovered factory panic", err)
	}
	if err := <-waiterResult; err != nil { t.Fatalf("waiting Acquire after factory panic: %v", err) }
	if got := fallbackFactories.Load(); got != 1 { t.Fatalf("fallback factory calls = %d, want 1", got) }
	if got := cleanups.Load(); got != 1 { t.Fatalf("cleanup calls = %d, want 1", got) }
	if stats := pool.Stats(); stats.Entries != 0 || stats.ActiveLeases != 0 || stats.Creating != 0 || stats.Releasing != 0 {
		t.Fatalf("pool stats after panic recovery = %+v, want empty idle pool", stats)
	}
	if err := pool.Validate(); err != nil { t.Fatalf("pool Validate after panic recovery: %v", err) }
}


func TestResourcePoolFactoryPanicWakesAllWaitersAndSharesRetry(t *testing.T) {
	pool := NewResourcePool()
	factoryEntered := make(chan struct{})
	finishFactory := make(chan struct{})
	firstDone := make(chan error, 1)
	const waiters = 12
	var fallbackFactories atomic.Int32
	var cleanups atomic.Int32
	type acquireResult struct { lease *ResourceLease; value any; err error }
	results := make(chan acquireResult, waiters)

	go func() {
		_, _, err := pool.Acquire(context.Background(), "panic-many-waiters", func(context.Context) (any, func(context.Context) error, error) {
			close(factoryEntered)
			<-finishFactory
			panic("initial factory panic")
		})
		firstDone <- err
	}()
	select {
	case <-factoryEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("initial factory did not start")
	}

	waiterObserved := make([]chan struct{}, waiters)
	for i := 0; i < waiters; i++ {
		waiterObserved[i] = make(chan struct{})
		ctx := resourcePoolWaitObservedContext{Context: context.Background(), observed: waiterObserved[i], observedOnce: &sync.Once{}}
		go func(ctx context.Context) {
			lease, value, err := pool.Acquire(ctx, "panic-many-waiters", func(context.Context) (any, func(context.Context) error, error) {
				fallbackFactories.Add(1)
				return "shared-after-panic", func(context.Context) error { cleanups.Add(1); return nil }, nil
			})
			results <- acquireResult{lease: lease, value: value, err: err}
		}(ctx)
	}
	// Release the initial factory only after every waiter has entered the wait branch.
	for i, observed := range waiterObserved {
		select {
		case <-observed:
		case <-time.After(5 * time.Second):
			t.Fatalf("waiter %d did not enter the in-flight wait", i)
		}
	}
	close(finishFactory)
	if err := <-firstDone; err == nil || !strings.Contains(err.Error(), "resource factory panic: initial factory panic") {
		t.Fatalf("initial Acquire error = %v, want recovered panic", err)
	}

	leases := make([]*ResourceLease, 0, waiters)
	for i := 0; i < waiters; i++ {
		select {
		case result := <-results:
			if result.err != nil { t.Fatalf("waiter %d Acquire: %v", i, result.err) }
			if result.value != "shared-after-panic" { t.Fatalf("waiter %d value = %v", i, result.value) }
			leases = append(leases, result.lease)
		case <-time.After(5 * time.Second):
			t.Fatalf("timed out waiting for waiter %d", i)
		}
	}
	if got := fallbackFactories.Load(); got != 1 { t.Fatalf("fallback factory calls = %d, want 1", got) }
	if stats := pool.Stats(); stats.Entries != 1 || stats.ActiveLeases != waiters {
		t.Fatalf("pool stats with recovered leases = %+v, want one entry and %d leases", stats, waiters)
	}
	for i, lease := range leases {
		if err := lease.Release(context.Background()); err != nil { t.Fatalf("waiter %d Release: %v", i, err) }
	}
	if got := cleanups.Load(); got != 1 { t.Fatalf("cleanup calls = %d, want 1", got) }
	if stats := pool.Stats(); stats.Entries != 0 || stats.ActiveLeases != 0 || stats.Creating != 0 || stats.Releasing != 0 {
		t.Fatalf("pool stats after waiter releases = %+v, want empty pool", stats)
	}
	if err := pool.Validate(); err != nil { t.Fatalf("pool Validate: %v", err) }
}

type resourcePoolWaitObservedContext struct {
	context.Context
	observed chan struct{}
	observedOnce *sync.Once
}

func (c resourcePoolWaitObservedContext) Done() <-chan struct{} {
	c.observedOnce.Do(func() { close(c.observed) })
	return c.Context.Done()
}

func TestResourcePoolCanceledInFlightWaiterDoesNotRetryAfterFactoryPanic(t *testing.T) {
	pool := NewResourcePool()
	factoryEntered := make(chan struct{})
	finishFactory := make(chan struct{})
	firstDone := make(chan error, 1)
	var fallbackFactories atomic.Int32

	go func() {
		_, _, err := pool.Acquire(context.Background(), "panic-canceled-waiter", func(context.Context) (any, func(context.Context) error, error) {
			close(factoryEntered)
			<-finishFactory
			panic("factory panic after waiter cancellation")
		})
		firstDone <- err
	}()
	select {
	case <-factoryEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("initial factory did not start")
	}

	baseCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	observed := make(chan struct{})
	waiterDone := make(chan error, 1)
	go func() {
		_, _, err := pool.Acquire(resourcePoolWaitObservedContext{Context: baseCtx, observed: observed, observedOnce: &sync.Once{}}, "panic-canceled-waiter", func(context.Context) (any, func(context.Context) error, error) {
			fallbackFactories.Add(1)
			return "unexpected", func(context.Context) error { return nil }, nil
		})
		waiterDone <- err
	}()
	select {
	case <-observed:
	case <-time.After(5 * time.Second):
		t.Fatal("waiter did not enter the in-flight wait")
	}
	cancel()
	select {
	case err := <-waiterDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("waiter Acquire error = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("canceled waiter did not return")
	}

	close(finishFactory)
	select {
	case err := <-firstDone:
		if err == nil || !strings.Contains(err.Error(), "resource factory panic: factory panic after waiter cancellation") {
			t.Fatalf("initial Acquire error = %v, want recovered panic", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("panicking factory did not finish")
	}
	if got := fallbackFactories.Load(); got != 0 {
		t.Fatalf("fallback factory calls = %d, want 0 after waiter cancellation", got)
	}
	if stats := pool.Stats(); stats.Entries != 0 || stats.Creating != 0 || stats.ActiveLeases != 0 {
		t.Fatalf("pool stats after panic = %+v, want empty pool", stats)
	}
	if err := pool.Validate(); err != nil {
		t.Fatalf("pool Validate: %v", err)
	}
}

func TestResourcePoolCanceledFinalReleaseDefersCleanupUntilRetry(t *testing.T) {
	pool := NewResourcePool()
	var calls atomic.Int32
	lease, _, err := pool.Acquire(context.Background(), "canceled-release", func(context.Context) (any, func(context.Context) error, error) {
		return "value", func(context.Context) error {
			calls.Add(1)
			return nil
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := lease.Release(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Release error = %v, want context.Canceled", err)
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("cleanup calls after canceled Release = %d, want 0", got)
	}
	if stats := pool.Stats(); stats.Entries != 1 || stats.ActiveLeases != 0 || stats.FailedCleanup != 1 {
		t.Fatalf("pool stats after canceled Release = %+v, want one retryable failed entry", stats)
	}
	if err := pool.Validate(); err != nil {
		t.Fatalf("pool Validate after canceled Release: %v", err)
	}

	if err := pool.RetryCleanup(context.Background(), "canceled-release"); err != nil {
		t.Fatalf("RetryCleanup: %v", err)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("cleanup calls after retry = %d, want 1", got)
	}
	if stats := pool.Stats(); stats.Entries != 0 || stats.FailedCleanup != 0 {
		t.Fatalf("pool stats after retry = %+v, want empty pool", stats)
	}
}

func TestResourcePoolCleanupPropagatesCancellationAfterSuccessfulCallback(t *testing.T) {
	t.Run("release", func(t *testing.T) {
		pool := NewResourcePool()
		ctx, cancel := context.WithCancel(context.Background())
		lease, _, err := pool.Acquire(context.Background(), "release", func(context.Context) (any, func(context.Context) error, error) {
			return "value", func(context.Context) error { cancel(); return nil }, nil
		})
		if err != nil { t.Fatal(err) }
		if err := lease.Release(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("Release error = %v, want context.Canceled", err)
		}
		if stats := pool.Stats(); stats.Entries != 0 || stats.FailedCleanup != 0 {
			t.Fatalf("pool stats after completed cleanup = %+v, want resource removed", stats)
		}
	})

	t.Run("retry", func(t *testing.T) {
		pool := NewResourcePool()
		var calls atomic.Int32
		var cancel context.CancelFunc
		lease, _, err := pool.Acquire(context.Background(), "retry", func(context.Context) (any, func(context.Context) error, error) {
			return "value", func(context.Context) error {
				if calls.Add(1) == 1 { return errors.New("initial cleanup failure") }
				cancel()
				return nil
			}, nil
		})
		if err != nil { t.Fatal(err) }
		if err := lease.Release(context.Background()); err == nil { t.Fatal("initial cleanup should fail") }
		ctx, cancelFn := context.WithCancel(context.Background())
		cancel = cancelFn
		defer cancelFn()
		if err := pool.RetryCleanup(ctx, "retry"); !errors.Is(err, context.Canceled) {
			t.Fatalf("RetryCleanup error = %v, want context.Canceled", err)
		}
		if stats := pool.Stats(); stats.Entries != 0 || stats.FailedCleanup != 0 {
			t.Fatalf("pool stats after completed retry = %+v, want resource removed", stats)
		}
	})
}

func TestResourcePoolFailedCleanupCanBeRetried(t *testing.T) {
	pool := NewResourcePool()
	var calls atomic.Int32
	lease, _, err := pool.Acquire(context.Background(), "cache", func(context.Context) (any, func(context.Context) error, error) {
		return 42, func(context.Context) error {
			if calls.Add(1) == 1 { return errors.New("temporary cleanup failure") }
			return nil
		}, nil
	})
	if err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); err == nil { t.Fatal("expected cleanup failure") }
	if stats := pool.Stats(); stats.FailedCleanup != 1 || stats.Entries != 1 { t.Fatalf("stats = %+v", stats) }
	if _, _, err := pool.Acquire(context.Background(), "cache", func(context.Context) (any, func(context.Context) error, error) { t.Fatal("factory must not run"); return nil,nil,nil }); err == nil {
		t.Fatal("acquire must not hide failed cleanup")
	}
	if err := pool.RetryCleanup(context.Background(), "cache"); err != nil { t.Fatal(err) }
	if got := pool.Stats().Entries; got != 0 { t.Fatalf("entries = %d, want 0", got) }
}

func TestResourcePoolCloseRejectsActiveLeasesAndClosesPool(t *testing.T) {
	pool := NewResourcePool()
	var cleaned atomic.Int32
	lease, _, err := pool.Acquire(context.Background(), "idle-on-close", func(context.Context) (any, func(context.Context) error, error) {
		return "resource", func(context.Context) error { cleaned.Add(1); return nil }, nil
	})
	if err != nil { t.Fatal(err) }
	if err := pool.Close(context.Background()); !errors.Is(err, ErrResourcePoolBusy) { t.Fatalf("Close error = %v", err) }
	if err := lease.Release(context.Background()); err != nil { t.Fatal(err) }
	// Re-acquire creates a live entry; release it only after verifying the
	// normal final-release path, then Close remains idempotent.
	if err := pool.Close(context.Background()); err != nil { t.Fatal(err) }
	if _, _, err := pool.Acquire(context.Background(), "late", func(context.Context) (any, func(context.Context) error, error) { return nil,nil,nil }); !errors.Is(err, ErrResourcePoolClosed) {
		t.Fatalf("Acquire after Close = %v", err)
	}
	if cleaned.Load() != 1 { t.Fatalf("cleanup calls = %d, want 1", cleaned.Load()) }
}

// Closing a pool must clean independent idle entries even when another key is leased.
func TestResourcePoolCloseCleansIdleEntriesWhileOtherLeaseIsActive(t *testing.T) {
	pool := NewResourcePool()
	var activeCleanupCalls, failedCleanupCalls atomic.Int32

	activeLease, _, err := pool.Acquire(context.Background(), "active", func(context.Context) (any, func(context.Context) error, error) {
		return "active-value", func(context.Context) error {
			activeCleanupCalls.Add(1)
			return nil
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	failedLease, _, err := pool.Acquire(context.Background(), "idle-failed", func(context.Context) (any, func(context.Context) error, error) {
		return "failed-value", func(context.Context) error {
			if failedCleanupCalls.Add(1) == 1 {
				return errors.New("initial cleanup failure")
			}
			return nil
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := failedLease.Release(context.Background()); err == nil {
		t.Fatal("expected initial cleanup failure")
	}

	if err := pool.Close(context.Background()); !errors.Is(err, ErrResourcePoolBusy) {
		t.Fatalf("Close error = %v, want ErrResourcePoolBusy", err)
	}
	if got := failedCleanupCalls.Load(); got != 2 {
		t.Fatalf("idle failed cleanup calls = %d, want retry during Close", got)
	}
	if got := activeCleanupCalls.Load(); got != 0 {
		t.Fatalf("active resource cleanup calls = %d, want 0 before lease release", got)
	}
	stats := pool.Stats()
	if !stats.Closed || stats.Entries != 1 || stats.ActiveLeases != 1 || stats.FailedCleanup != 0 {
		t.Fatalf("stats after partial Close = %+v, want only the active lease retained", stats)
	}
	if err := activeLease.Release(context.Background()); err != nil {
		t.Fatalf("release active lease after Close: %v", err)
	}
	if got := activeCleanupCalls.Load(); got != 1 {
		t.Fatalf("active cleanup calls = %d, want 1", got)
	}
	if err := pool.Close(context.Background()); err != nil {
		t.Fatalf("final Close: %v", err)
	}
	if stats := pool.Stats(); stats.Entries != 0 || !stats.Closed {
		t.Fatalf("final stats = %+v, want closed empty pool", stats)
	}
}

// Close runs independent resource cleanups in stable key order.
func TestResourcePoolCloseCleansEntriesInKeyOrder(t *testing.T) {
	pool := NewResourcePool()
	var mu sync.Mutex
	var cleaned []string
	calls := make(map[string]int)
	for _, key := range []string{"zeta", "alpha", "middle"} {
		key := key
		lease, _, err := pool.Acquire(context.Background(), key, func(context.Context) (any, func(context.Context) error, error) {
			return key, func(context.Context) error {
				mu.Lock()
				defer mu.Unlock()
				calls[key]++
				if calls[key] == 1 {
					return errors.New("retain until Close")
				}
				cleaned = append(cleaned, key)
				return nil
			}, nil
		})
		if err != nil {
			t.Fatalf("Acquire %s: %v", key, err)
		}
		if err := lease.Release(context.Background()); err == nil {
			t.Fatalf("Release %s: expected retained cleanup failure", key)
		}
	}

	if err := pool.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	want := []string{"alpha", "middle", "zeta"}
	if !reflect.DeepEqual(cleaned, want) {
		t.Fatalf("cleanup order = %v, want %v", cleaned, want)
	}
	if stats := pool.Stats(); !stats.Closed || stats.Entries != 0 {
		t.Fatalf("stats after Close = %+v, want closed empty pool", stats)
	}
}

// Close aggregates cleanup failures in the same stable order as callbacks.
func TestResourcePoolCloseAggregatesFailuresInKeyOrder(t *testing.T) {
	pool := NewResourcePool()
	for _, key := range []string{"zeta", "alpha", "middle"} {
		key := key
		lease, _, err := pool.Acquire(context.Background(), key, func(context.Context) (any, func(context.Context) error, error) {
			return key, func(context.Context) error {
				return errors.New("cleanup failed for " + key)
			}, nil
		})
		if err != nil {
			t.Fatalf("Acquire %s: %v", key, err)
		}
		if err := lease.Release(context.Background()); err == nil {
			t.Fatalf("Release %s: expected cleanup failure", key)
		}
	}

	closeErr := pool.Close(context.Background())
	if closeErr == nil {
		t.Fatal("Close: expected aggregated cleanup failures")
	}
	message := closeErr.Error()
	alpha := strings.Index(message, "alpha: cleanup failed for alpha")
	middle := strings.Index(message, "middle: cleanup failed for middle")
	zeta := strings.Index(message, "zeta: cleanup failed for zeta")
	if alpha < 0 || middle < 0 || zeta < 0 {
		t.Fatalf("Close error %q does not contain all keyed failures", message)
	}
	if !(alpha < middle && middle < zeta) {
		t.Fatalf("Close failures are not key-sorted: %q", message)
	}
	if stats := pool.Stats(); !stats.Closed || stats.FailedCleanup != 3 {
		t.Fatalf("stats after failed Close = %+v, want three retryable failures", stats)
	}
}

// A panic from a cleanup callback is converted into a retryable cleanup failure.
func TestResourcePoolCloseRecoversCleanupPanicAndCanRetry(t *testing.T) {
	pool := NewResourcePool()
	var calls atomic.Int32
	lease, _, err := pool.Acquire(context.Background(), "panic-close", func(context.Context) (any, func(context.Context) error, error) {
		return "value", func(context.Context) error {
			if calls.Add(1) < 3 {
				panic("cleanup exploded")
			}
			return nil
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := lease.Release(context.Background()); err == nil || !strings.Contains(err.Error(), "cleanup exploded") {
		t.Fatalf("Release error = %v, want recovered cleanup panic", err)
	}
	if err := pool.Close(context.Background()); err == nil || !strings.Contains(err.Error(), "cleanup exploded") {
		t.Fatalf("first Close error = %v, want retained panic failure", err)
	}
	if stats := pool.Stats(); !stats.Closed || stats.FailedCleanup != 1 {
		t.Fatalf("stats after recovered panic = %+v, want one retryable failure", stats)
	}
	if err := pool.Close(context.Background()); err != nil {
		t.Fatalf("Close retry after panic: %v", err)
	}
	if stats := pool.Stats(); stats.Entries != 0 || !stats.Closed {
		t.Fatalf("final stats = %+v, want closed empty pool", stats)
	}
	if calls.Load() != 3 {
		t.Fatalf("cleanup calls = %d, want 3 (release, failed close, successful retry)", calls.Load())
	}
}

// Close must not begin another cleanup callback after its context is canceled.
func TestResourcePoolCloseStopsBeforeNextCleanupAfterCancellation(t *testing.T) {
	pool := NewResourcePool()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var callsMu sync.Mutex
	calls := make([]string, 0, 3)
	attempts := make(map[string]int)
	for _, key := range []string{"zeta", "alpha", "middle"} {
		key := key
		lease, _, err := pool.Acquire(context.Background(), key, func(context.Context) (any, func(context.Context) error, error) {
			return key, func(context.Context) error {
				callsMu.Lock()
				calls = append(calls, key)
				attempts[key]++
				attempt := attempts[key]
				callsMu.Unlock()
				if attempt == 1 {
					return errors.New("retain for close")
				}
				if key == "alpha" {
					cancel()
				}
				return nil
			}, nil
		})
		if err != nil { t.Fatalf("Acquire %s: %v", key, err) }
		if err := lease.Release(context.Background()); err == nil {
			t.Fatalf("Release %s: expected initial cleanup failure", key)
		}
	}
	callsMu.Lock()
	calls = nil
	callsMu.Unlock()

	if err := pool.Close(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Close error = %v, want context.Canceled", err)
	}
	callsMu.Lock()
	got := append([]string(nil), calls...)
	callsMu.Unlock()
	if !reflect.DeepEqual(got, []string{"alpha"}) {
		t.Fatalf("cleanup calls after cancellation = %v, want only alpha", got)
	}
	if stats := pool.Stats(); !stats.Closed || stats.Entries != 2 || stats.FailedCleanup != 2 || stats.Releasing != 0 {
		t.Fatalf("stats after canceled Close = %+v, want two retryable failures and no releasing entries", stats)
	}
	if err := pool.Close(context.Background()); err != nil {
		t.Fatalf("Close retry: %v", err)
	}
	if stats := pool.Stats(); stats.Entries != 0 || !stats.Closed {
		t.Fatalf("final stats = %+v, want closed empty pool", stats)
	}
}

func TestResourcePoolCanceledWaiterDoesNotCreateDuplicate(t *testing.T) {
	pool := NewResourcePool()
	entered := make(chan struct{})
	unblock := make(chan struct{})
	firstDone := make(chan error, 1)
	go func() {
		lease, _, err := pool.Acquire(context.Background(), "slow", func(context.Context) (any, func(context.Context) error, error) {
			close(entered); <-unblock
			return "ok", func(context.Context) error { return nil }, nil
		})
		if err == nil { _ = lease.Release(context.Background()) }
		firstDone <- err
	}()
	<-entered
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := pool.Acquire(ctx, "slow", func(context.Context) (any, func(context.Context) error, error) { t.Fatal("duplicate factory"); return nil,nil,nil }); !errors.Is(err, context.Canceled) {
		t.Fatalf("Acquire error = %v, want context.Canceled", err)
	}
	close(unblock)
	if err := <-firstDone; err != nil { t.Fatal(err) }
}

// Cancellation before an idle entry's cleanup starts must restore its
// original non-failed state rather than reporting a cleanup failure.
func TestResourcePoolCloseCancellationRestoresUntouchedIdleEntry(t *testing.T) {
	pool := NewResourcePool()
	ctx, cancel := context.WithCancel(context.Background())
	var pendingCalls atomic.Int32
	pool.mu.Lock()
	pool.entries = map[string]*resourcePoolEntry{
		"alpha": {
			key: "alpha",
			changed: make(chan struct{}),
			cleanup: func(context.Context) error {
				cancel()
				return nil
			},
		},
		"zeta": {
			key: "zeta",
			changed: make(chan struct{}),
			cleanup: func(context.Context) error {
				pendingCalls.Add(1)
				return nil
			},
		},
	}
	pool.mu.Unlock()

	if err := pool.Close(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Close error = %v, want context.Canceled", err)
	}
	statuses := pool.ResourceStatuses()
	if len(statuses) != 1 || statuses[0].Key != "zeta" || statuses[0].State != ResourcePoolEntryCleanupPending || !statuses[0].HasCleanup {
		t.Fatalf("untouched entry status = %+v, want zeta pending cleanup with callback retained", statuses)
	}
	if err := pool.Validate(); err != nil {
		t.Fatalf("pool invariants after canceled Close: %v", err)
	}
	events := pool.LifecycleEvents()
	last := events[len(events)-1]
	if last.Key != "zeta" || last.From != ResourcePoolEntryReleasing || last.To != ResourcePoolEntryCleanupPending {
		t.Fatalf("untouched entry restoration event = %+v", last)
	}
	if pendingCalls.Load() != 0 {
		t.Fatalf("untouched cleanup calls = %d, want 0", pendingCalls.Load())
	}
	if err := pool.Close(context.Background()); err != nil {
		t.Fatalf("Close retry: %v", err)
	}
	if pendingCalls.Load() != 1 {
		t.Fatalf("cleanup calls after retry = %d, want 1", pendingCalls.Load())
	}
}

func TestResourcePoolCloseDetachesDisposedEntryWhenDependencyCleanupFails(t *testing.T) {
	pool := NewResourcePool()
	dependencyErr := errors.New("shared dependency cleanup failed")
	lease, _, err := pool.Acquire(context.Background(), "disposed-parent", func(context.Context) (any, func(context.Context) error, error) {
		return "parent", func(context.Context) error {
			return detachedResourcePoolCleanupError(dependencyErr)
		}, nil
	})
	if err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); err == nil || !errors.Is(err, dependencyErr) {
		t.Fatalf("Release error = %v, want dependency cleanup error", err)
	}
	if stats := pool.Stats(); stats.Entries != 0 || stats.FailedCleanup != 0 {
		t.Fatalf("disposed parent retained after dependency failure: %+v", stats)
	}
	if err := pool.Validate(); err != nil { t.Fatalf("pool validation: %v", err) }
}

func TestResourcePoolCloseRetriesPreviouslyFailedCleanup(t *testing.T) {
	pool := NewResourcePool()
	var calls atomic.Int32
	lease, _, err := pool.Acquire(context.Background(), "close-retry", func(context.Context) (any, func(context.Context) error, error) {
		return "value", func(context.Context) error {
			if calls.Add(1) == 1 { return errors.New("first cleanup fails") }
			return nil
		}, nil
	})
	if err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); err == nil { t.Fatal("expected first cleanup failure") }
	if err := pool.Close(context.Background()); err != nil { t.Fatalf("Close should retry and clean failed entry: %v", err) }
	if stats := pool.Stats(); !stats.Closed || stats.Entries != 0 { t.Fatalf("stats after close: %+v", stats) }
	if calls.Load() != 2 { t.Fatalf("cleanup calls = %d, want 2", calls.Load()) }
}

func TestResourcePoolCloseDoesNotOverlapActiveRetryCleanup(t *testing.T) {
	pool := NewResourcePool()
	var cleanupCalls atomic.Int32
	cleanupEntered := make(chan struct{})
	finishCleanup := make(chan struct{})
	entry := &resourcePoolEntry{
		key: "retry-close-handoff", refs: 0,
		failed: errors.New("previous cleanup failed"),
		changed: make(chan struct{}),
		cleanup: func(context.Context) error {
			cleanupCalls.Add(1)
			close(cleanupEntered)
			<-finishCleanup
			return nil
		},
	}
	pool.entries[entry.key] = entry

	retryDone := make(chan error, 1)
	go func() { retryDone <- pool.RetryCleanup(context.Background(), entry.key) }()
	select {
	case <-cleanupEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("RetryCleanup did not enter failed-entry cleanup")
	}

	closeDone := make(chan error, 1)
	go func() { closeDone <- pool.Close(context.Background()) }()
	select {
	case err := <-closeDone:
		if !errors.Is(err, ErrResourcePoolBusy) {
			t.Fatalf("Close while retry cleanup is active = %v, want ErrResourcePoolBusy", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Close did not report the in-flight retry cleanup")
	}
	if got := cleanupCalls.Load(); got != 1 {
		t.Fatalf("cleanup callbacks overlapped or repeated: calls = %d, want 1", got)
	}

	close(finishCleanup)
	select {
	case err := <-retryDone:
		if err != nil { t.Fatalf("RetryCleanup: %v", err) }
	case <-time.After(5 * time.Second):
		t.Fatal("RetryCleanup did not finish")
	}
	if err := pool.Close(context.Background()); err != nil {
		t.Fatalf("Close after retry cleanup completed: %v", err)
	}
	if got := cleanupCalls.Load(); got != 1 {
		t.Fatalf("cleanup calls after Close retry = %d, want 1", got)
	}
	if stats := pool.Stats(); stats.Entries != 0 || stats.FailedCleanup != 0 || !stats.Closed {
		t.Fatalf("pool state after retry/close handoff: %+v", stats)
	}
}

func TestResourcePoolRetryCleanupWaitsForCloseFailure(t *testing.T) {
	pool := NewResourcePool()
	var cleanupCalls atomic.Int32
	cleanupEntered := make(chan struct{})
	finishCleanup := make(chan struct{})
	entry := &resourcePoolEntry{
		key: "close-retry-handoff", refs: 0,
		failed: errors.New("previous cleanup failed"),
		changed: make(chan struct{}),
		cleanup: func(context.Context) error {
			if cleanupCalls.Add(1) == 1 {
				close(cleanupEntered)
				<-finishCleanup
				return errors.New("close cleanup failed")
			}
			return nil
		},
	}
	pool.entries[entry.key] = entry

	closeDone := make(chan error, 1)
	go func() { closeDone <- pool.Close(context.Background()) }()
	select {
	case <-cleanupEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("Close did not enter failed-entry cleanup")
	}

	retryDone := make(chan error, 1)
	go func() { retryDone <- pool.RetryCleanup(context.Background(), entry.key) }()
	// Allow RetryCleanup to observe the releasing entry and subscribe to its
	// state-change notification before the Close-owned cleanup is released.
	time.Sleep(20 * time.Millisecond)
	close(finishCleanup)

	select {
	case err := <-closeDone:
		if err == nil || !strings.Contains(err.Error(), "close cleanup failed") {
			t.Fatalf("Close error = %v, want close cleanup failure", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Close did not finish after cleanup was released")
	}
	select {
	case err := <-retryDone:
		if err != nil {
			t.Fatalf("RetryCleanup after Close failure: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("RetryCleanup did not resume after Close failure")
	}
	if got := cleanupCalls.Load(); got != 2 {
		t.Fatalf("cleanup calls = %d, want 2", got)
	}
	if stats := pool.Stats(); stats.Entries != 0 || stats.FailedCleanup != 0 {
		t.Fatalf("pool retained cleanup state after retry handoff: %+v", stats)
	}
}

func TestResourcePoolCloseCanBeRetriedAfterCleanupFailure(t *testing.T) {
	pool := NewResourcePool()
	var calls atomic.Int32
	lease, _, err := pool.Acquire(context.Background(), "close-failure", func(context.Context) (any, func(context.Context) error, error) {
		return "value", func(context.Context) error {
			if calls.Add(1) < 3 { return errors.New("cleanup still failing") }
			return nil
		}, nil
	})
	if err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); err == nil { t.Fatal("expected release cleanup failure") }
	closeErr := pool.Close(context.Background())
	if closeErr == nil { t.Fatal("expected first Close cleanup failure") }
	if errors.Is(closeErr, ErrResourcePoolBusy) {
		t.Fatalf("Close classified its completed cleanup failure as Busy: %v", closeErr)
	}
	if stats := pool.Stats(); !stats.Closed || stats.FailedCleanup != 1 { t.Fatalf("stats after failed Close: %+v", stats) }
	if err := pool.Close(context.Background()); err != nil { t.Fatalf("second Close should retry failed cleanup: %v", err) }
	if stats := pool.Stats(); !stats.Closed || stats.Entries != 0 { t.Fatalf("stats after successful retry: %+v", stats) }
	if calls.Load() != 3 { t.Fatalf("cleanup calls = %d, want 3", calls.Load()) }
}

func TestResourcePoolCanceledFactoryRetainsFailedRollback(t *testing.T) {
	pool := NewResourcePool()
	ctx, cancel := context.WithCancel(context.Background())
	var cleanupCalls atomic.Int32
	_, _, err := pool.Acquire(ctx, "cancel-create", func(context.Context) (any, func(context.Context) error, error) {
		cancel()
		return "allocated", func(context.Context) error {
			if cleanupCalls.Add(1) == 1 { return errors.New("rollback failed") }
			return nil
		}, nil
	})
	if !errors.Is(err, context.Canceled) { t.Fatalf("Acquire error = %v, want context.Canceled", err) }
	if stats := pool.Stats(); stats.Entries != 1 || stats.FailedCleanup != 1 { t.Fatalf("failed rollback not retained: %+v", stats) }
	events := pool.LifecycleEvents()
	if len(events) != 2 || events[1].From != ResourcePoolEntryCreating || events[1].To != ResourcePoolEntryCleanupFailed {
		t.Fatalf("canceled factory rollback lifecycle events = %+v", events)
	}
	if err := pool.RetryCleanup(context.Background(), "cancel-create"); err != nil { t.Fatal(err) }
	if stats := pool.Stats(); stats.Entries != 0 { t.Fatalf("entries after rollback retry = %d, want 0", stats.Entries) }
}

func TestResourcePoolFactoryErrorRollsBackPartialResource(t *testing.T) {
	pool := NewResourcePool()
	var cleanups atomic.Int32
	_, _, err := pool.Acquire(context.Background(), "partial", func(context.Context) (any, func(context.Context) error, error) {
		return "partially-created", func(context.Context) error { cleanups.Add(1); return nil }, errors.New("factory failed")
	})
	if err == nil { t.Fatal("expected factory error") }
	if cleanups.Load() != 1 { t.Fatalf("rollback cleanup calls = %d, want 1", cleanups.Load()) }
	if stats := pool.Stats(); stats.Entries != 0 { t.Fatalf("entries after successful rollback = %d, want 0", stats.Entries) }
	events := pool.LifecycleEvents()
	if len(events) != 2 || events[0].From != ResourcePoolEntryInvalid || events[0].To != ResourcePoolEntryCreating || events[1].From != ResourcePoolEntryCreating || events[1].To != ResourcePoolEntryInvalid {
		t.Fatalf("factory rollback lifecycle events = %+v", events)
	}
}

func TestResourcePoolFactoryRollbackFailureCanBeRetried(t *testing.T) {
	pool := NewResourcePool()
	var cleanups atomic.Int32
	_, _, err := pool.Acquire(context.Background(), "partial-failure", func(context.Context) (any, func(context.Context) error, error) {
		return "partial", func(context.Context) error {
			if cleanups.Add(1) == 1 { return errors.New("rollback failed") }
			return nil
		}, errors.New("factory failed")
	})
	if err == nil { t.Fatal("expected joined factory and rollback error") }
	if stats := pool.Stats(); stats.Entries != 1 || stats.FailedCleanup != 1 { t.Fatalf("stats = %+v", stats) }
	beforeRetry := pool.LifecycleEvents()
	if len(beforeRetry) != 2 || beforeRetry[1].From != ResourcePoolEntryCreating || beforeRetry[1].To != ResourcePoolEntryCleanupFailed {
		t.Fatalf("failed factory rollback lifecycle events = %+v", beforeRetry)
	}
	if err := pool.RetryCleanup(context.Background(), "partial-failure"); err != nil { t.Fatal(err) }
	allEvents := pool.LifecycleEvents()
	if got := allEvents[len(allEvents)-1].To; got != ResourcePoolEntryInvalid { t.Fatalf("retry terminal state = %q, want invalid", got) }
	if stats := pool.Stats(); stats.Entries != 0 { t.Fatalf("entries after retry = %d, want 0", stats.Entries) }
}

func TestResourcePoolLeaksReportOwnersAndAge(t *testing.T) {
	pool := NewResourcePool()
	leaseA, _, err := pool.AcquireOwned(context.Background(), "shared", "session-A", func(context.Context) (any, func(context.Context) error, error) {
		return struct{ Name string }{"db"}, func(context.Context) error { return nil }, nil
	})
	if err != nil { t.Fatal(err) }
	leaseB, _, err := pool.AcquireOwned(context.Background(), "shared", "session-B", func(context.Context) (any, func(context.Context) error, error) {
		t.Fatal("shared resource factory must run once")
		return nil, nil, nil
	})
	if err != nil { t.Fatal(err) }
	time.Sleep(2 * time.Millisecond)
	leaks := pool.Leaks(time.Millisecond)
	if len(leaks) != 1 { t.Fatalf("leaks = %d, want 1", len(leaks)) }
	leak := leaks[0]
	if leak.Key != "shared" || leak.References != 2 || leak.ValueType != "struct { Name string }" {
		t.Fatalf("unexpected leak diagnostic: %+v", leak)
	}
	if len(leak.Leases) != 2 { t.Fatalf("lease diagnostics = %d, want 2", len(leak.Leases)) }
	owners := map[string]bool{}
	for _, item := range leak.Leases { owners[item.Owner] = true }
	if !owners["session-A"] || !owners["session-B"] { t.Fatalf("owners = %+v", owners) }
	if got := pool.Leaks(time.Hour); len(got) != 0 { t.Fatalf("young leak query returned %d entries", len(got)) }
	if err := leaseA.Release(context.Background()); err != nil { t.Fatal(err) }
	if err := leaseB.Release(context.Background()); err != nil { t.Fatal(err) }
}

func TestResourceLeaseConcurrentReleaseReturnsSameFailure(t *testing.T) {
	pool := NewResourcePool()
	lease, _, err := pool.Acquire(context.Background(), "once", func(context.Context) (any, func(context.Context) error, error) {
		return "value", func(context.Context) error { return errors.New("cleanup failure") }, nil
	})
	if err != nil { t.Fatal(err) }
	const callers = 12
	results := make(chan error, callers)
	var wg sync.WaitGroup
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); results <- lease.Release(context.Background()) }()
	}
	wg.Wait()
	close(results)
	for err := range results {
		if err == nil || err.Error() != "cleanup failure" { t.Fatalf("concurrent Release returned %v, want cleanup failure", err) }
	}
	if stats := pool.Stats(); stats.Entries != 1 || stats.FailedCleanup != 1 || stats.ActiveLeases != 0 {
		t.Fatalf("stats after concurrent release = %+v", stats)
	}
	if err := pool.RetryCleanup(context.Background(), "once"); err == nil { t.Fatal("retry should retain cleanup failure") }
}

func TestResourcePoolLeaksExcludeInFlightFactory(t *testing.T) {
	pool := NewResourcePool()
	entered := make(chan struct{})
	unblock := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		lease, _, err := pool.AcquireOwned(context.Background(), "creating", "factory-owner", func(context.Context) (any, func(context.Context) error, error) {
			close(entered)
			<-unblock
			return "ready", func(context.Context) error { return nil }, nil
		})
		if err == nil { err = lease.Release(context.Background()) }
		done <- err
	}()
	<-entered
	if leaks := pool.Leaks(0); len(leaks) != 0 { t.Fatalf("in-flight factory reported as leak: %+v", leaks) }
	if stats := pool.Stats(); stats.Creating != 1 || stats.ActiveLeases != 0 {
		t.Fatalf("in-flight factory stats = %+v", stats)
	}
	close(unblock)
	if err := <-done; err != nil { t.Fatal(err) }
}

// P10-194: ResourcePool rollback preserves caller values while detaching cancellation.
func TestResourcePoolCanceledFactoryRollbackPreservesContextValues(t *testing.T) {
	type contextKey struct{}
	key := contextKey{}
	base := context.WithValue(context.Background(), key, "pool-cancel-rollback")
	ctx, cancel := context.WithCancel(base)
	var cleanupValue any
	var cleanupErr error
	_, _, err := NewResourcePool().Acquire(ctx, "cancel-context", func(context.Context) (any, func(context.Context) error, error) {
		cancel()
		return "allocated", func(cleanupCtx context.Context) error { cleanupValue = cleanupCtx.Value(key); cleanupErr = cleanupCtx.Err(); return nil }, nil
	})
	if !errors.Is(err, context.Canceled) { t.Fatalf("Acquire error = %v, want context.Canceled", err) }
	if cleanupValue != "pool-cancel-rollback" { t.Fatalf("rollback context value = %v", cleanupValue) }
	if cleanupErr != nil { t.Fatalf("rollback context error = %v, want nil", cleanupErr) }
}

func TestResourcePoolFactoryErrorRollbackPreservesContextValues(t *testing.T) {
	type contextKey struct{}
	key := contextKey{}
	ctx := context.WithValue(context.Background(), key, "pool-factory-rollback")
	var cleanupValue any
	var cleanupErr error
	_, _, err := NewResourcePool().Acquire(ctx, "factory-context", func(context.Context) (any, func(context.Context) error, error) {
		return "partially-allocated", func(cleanupCtx context.Context) error { cleanupValue = cleanupCtx.Value(key); cleanupErr = cleanupCtx.Err(); return nil }, errors.New("factory failed after partial allocation")
	})
	if err == nil || err.Error() != "factory failed after partial allocation" { t.Fatalf("Acquire error = %v, want factory error", err) }
	if cleanupValue != "pool-factory-rollback" { t.Fatalf("rollback context value = %v", cleanupValue) }
	if cleanupErr != nil { t.Fatalf("rollback context error = %v, want nil", cleanupErr) }
}

func TestResourcePoolCanceledFactoryRollbackRetainsRetryableCleanupFailure(t *testing.T) {
	type contextKey struct{}
	key := contextKey{}
	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), key, "retry-context"))
	var calls atomic.Int32
	pool := NewResourcePool()
	_, _, err := pool.Acquire(ctx, "cancel-retry-context", func(context.Context) (any, func(context.Context) error, error) {
		cancel()
		return "allocated", func(cleanupCtx context.Context) error {
			// Only the rollback invocation derives its context from Acquire;
			// RetryCleanup uses the caller-supplied context.
			if calls.Add(1) == 1 {
				if cleanupCtx.Value(key) != "retry-context" { t.Errorf("rollback context lost value: %v", cleanupCtx.Value(key)) }
				if cleanupCtx.Err() != nil { t.Errorf("rollback context unexpectedly canceled: %v", cleanupCtx.Err()) }
				return errors.New("first rollback attempt failed")
			}
			return nil
		}, nil
	})
	if !errors.Is(err, context.Canceled) { t.Fatalf("Acquire error = %v, want context.Canceled", err) }
	if stats := pool.Stats(); stats.Entries != 1 || stats.FailedCleanup != 1 { t.Fatalf("failed rollback was not retained: %+v", stats) }
	if err := pool.RetryCleanup(context.Background(), "cancel-retry-context"); err != nil { t.Fatal(err) }
	if stats := pool.Stats(); stats.Entries != 0 || stats.FailedCleanup != 0 { t.Fatalf("stats after retry = %+v", stats) }
}

func TestResourcePoolConcurrentRetryWaitsForSuccessfulCleanup(t *testing.T) {
	pool := NewResourcePool()
	var calls atomic.Int32
	entered := make(chan struct{})
	unblock := make(chan struct{})
	lease, _, err := pool.Acquire(context.Background(), "retry-shared", func(context.Context) (any, func(context.Context) error, error) {
		return "value", func(context.Context) error {
			switch calls.Add(1) {
			case 1:
				return errors.New("initial cleanup failure")
			case 2:
				close(entered)
				<-unblock
				return nil
			default:
				return nil
			}
		}, nil
	})
	if err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); err == nil { t.Fatal("expected initial cleanup failure") }

	firstDone := make(chan error, 1)
	go func() { firstDone <- pool.RetryCleanup(context.Background(), "retry-shared") }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("first retry did not enter cleanup")
	}
	secondDone := make(chan error, 1)
	go func() { secondDone <- pool.RetryCleanup(context.Background(), "retry-shared") }()
	select {
	case err := <-secondDone:
		t.Fatalf("concurrent retry returned before cleanup completed: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	close(unblock)
	if err := <-firstDone; err != nil { t.Fatalf("first retry: %v", err) }
	if err := <-secondDone; err != nil { t.Fatalf("second retry should observe completed cleanup: %v", err) }
	if calls.Load() != 2 { t.Fatalf("cleanup calls = %d, want 2", calls.Load()) }
}

// A retry waiter should take over when the in-flight cleanup attempt fails.
func TestResourcePoolConcurrentRetryTakesOverAfterFailure(t *testing.T) {
	pool := NewResourcePool()
	var calls atomic.Int32
	entered := make(chan struct{})
	unblock := make(chan struct{})
	lease, _, err := pool.Acquire(context.Background(), "retry-takeover", func(context.Context) (any, func(context.Context) error, error) {
		return "value", func(context.Context) error {
			switch calls.Add(1) {
			case 1:
				return errors.New("initial cleanup failure")
			case 2:
				close(entered)
				<-unblock
				return errors.New("concurrent retry failed")
			default:
				return nil
			}
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := lease.Release(context.Background()); err == nil {
		t.Fatal("expected initial cleanup failure")
	}

	firstDone := make(chan error, 1)
	go func() { firstDone <- pool.RetryCleanup(context.Background(), "retry-takeover") }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("first retry did not enter cleanup")
	}

	secondDone := make(chan error, 1)
	go func() { secondDone <- pool.RetryCleanup(context.Background(), "retry-takeover") }()
	select {
	case err := <-secondDone:
		t.Fatalf("waiting retry returned before first attempt completed: %v", err)
	case <-time.After(30 * time.Millisecond):
	}

	close(unblock)
	if err := <-firstDone; err == nil || !strings.Contains(err.Error(), "concurrent retry failed") {
		t.Fatalf("first retry error = %v, want concurrent retry failure", err)
	}
	if err := <-secondDone; err != nil {
		t.Fatalf("waiting retry should take over and recover: %v", err)
	}
	if got := calls.Load(); got != 3 {
		t.Fatalf("cleanup calls = %d, want initial + failed retry + takeover retry", got)
	}
	if statuses := pool.ResourceStatuses(); len(statuses) != 0 {
		t.Fatalf("statuses after takeover recovery = %+v, want empty", statuses)
	}
}

type resourcePoolDoneObservedContext struct {
	context.Context
	doneCalled chan struct{}
	once sync.Once
}

func (c *resourcePoolDoneObservedContext) Done() <-chan struct{} {
	c.once.Do(func() { close(c.doneCalled) })
	return c.Context.Done()
}

func TestResourcePoolRetryWaitHonorsContextCancellation(t *testing.T) {
	pool := NewResourcePool()
	var calls atomic.Int32
	entered := make(chan struct{})
	unblock := make(chan struct{})
	lease, _, err := pool.Acquire(context.Background(), "retry-cancel", func(context.Context) (any, func(context.Context) error, error) {
		return "value", func(context.Context) error {
			if calls.Add(1) == 1 { return errors.New("initial cleanup failure") }
			close(entered)
			<-unblock
			return nil
		}, nil
	})
	if err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); err == nil { t.Fatal("expected initial cleanup failure") }
	firstDone := make(chan error, 1)
	go func() { firstDone <- pool.RetryCleanup(context.Background(), "retry-cancel") }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("first retry did not enter cleanup")
	}
	ctx, cancel := context.WithCancel(context.Background())
	waitCtx := &resourcePoolDoneObservedContext{Context: ctx, doneCalled: make(chan struct{})}
	secondDone := make(chan error, 1)
	go func() { secondDone <- pool.RetryCleanup(waitCtx, "retry-cancel") }()
	select {
	case <-waitCtx.doneCalled:
	case <-time.After(2 * time.Second):
		t.Fatal("waiting retry did not reach the state-change wait")
	}
	cancel()
	select {
	case err := <-secondDone:
		if !errors.Is(err, context.Canceled) { t.Fatalf("waiting retry error = %v, want context.Canceled", err) }
	case <-time.After(2 * time.Second):
		t.Fatal("waiting retry did not honor context cancellation")
	}
	close(unblock)
	if err := <-firstDone; err != nil { t.Fatalf("first retry: %v", err) }
}


func TestResourcePoolConcurrentCloseWaitsForActiveCleanup(t *testing.T) {
	pool := NewResourcePool()
	var calls atomic.Int32
	entered := make(chan struct{})
	unblock := make(chan struct{})
	lease, _, err := pool.Acquire(context.Background(), "close-shared", func(context.Context) (any, func(context.Context) error, error) {
		return "value", func(context.Context) error {
			if calls.Add(1) == 1 { return errors.New("initial cleanup failure") }
			close(entered)
			<-unblock
			return nil
		}, nil
	})
	if err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); err == nil { t.Fatal("expected initial cleanup failure") }
	firstDone := make(chan error, 1)
	go func() { firstDone <- pool.Close(context.Background()) }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("first Close did not enter cleanup")
	}
	secondDone := make(chan error, 1)
	go func() { secondDone <- pool.Close(context.Background()) }()
	select {
	case err := <-secondDone:
		t.Fatalf("second Close returned while first cleanup was active: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	close(unblock)
	if err := <-firstDone; err != nil { t.Fatalf("first Close: %v", err) }
	if err := <-secondDone; err != nil { t.Fatalf("second Close: %v", err) }
	if calls.Load() != 2 { t.Fatalf("cleanup calls = %d, want 2", calls.Load()) }
	if stats := pool.Stats(); stats.Entries != 0 || !stats.Closed { t.Fatalf("final pool stats = %+v", stats) }
}

type closeObservedContext struct {
	context.Context
	calls    atomic.Int32
	atCheck  chan struct{}
	proceed  chan struct{}
}

func (c *closeObservedContext) Err() error {
	if c.calls.Add(1) == 2 {
		close(c.atCheck)
		<-c.proceed
		// Model cancellation immediately after the gate-level check returns.
		return nil
	}
	return c.Context.Err()
}

func TestResourcePoolCloseChecksCancellationAfterLockWait(t *testing.T) {
	pool := NewResourcePool()
	pool.closeGate = make(chan struct{}, 1)
	base, cancel := context.WithCancel(context.Background())
	defer cancel()
	ctx := &closeObservedContext{
		Context: base,
		atCheck: make(chan struct{}),
		proceed: make(chan struct{}),
	}
	done := make(chan error, 1)
	go func() { done <- pool.Close(ctx) }()
	select {
	case <-ctx.atCheck:
	case <-time.After(5 * time.Second):
		t.Fatal("Close did not reach the gate-level cancellation check")
	}

	// Pause the caller after its gate-level check, then make it contend on mu.
	pool.mu.Lock()
	close(ctx.proceed)
	cancel()
	pool.mu.Unlock()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Close error = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Close did not return after cancellation")
	}
	if stats := pool.Stats(); stats.Closed {
		t.Fatalf("pool became closed after canceled Close: %+v", stats)
	}
}

func TestResourcePoolCloseWaitHonorsContextCancellation(t *testing.T) {
	pool := NewResourcePool()
	var calls atomic.Int32
	entered := make(chan struct{})
	unblock := make(chan struct{})
	lease, _, err := pool.Acquire(context.Background(), "close-cancel", func(context.Context) (any, func(context.Context) error, error) {
		return "value", func(context.Context) error {
			if calls.Add(1) == 1 { return errors.New("initial cleanup failure") }
			close(entered)
			<-unblock
			return nil
		}, nil
	})
	if err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); err == nil { t.Fatal("expected initial cleanup failure") }
	firstDone := make(chan error, 1)
	go func() { firstDone <- pool.Close(context.Background()) }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("first Close did not enter cleanup")
	}
	eventsBeforeWaiter := len(pool.LifecycleEvents())
	ctx, cancel := context.WithCancel(context.Background())
	secondDone := make(chan error, 1)
	go func() { secondDone <- pool.Close(ctx) }()
	time.Sleep(25 * time.Millisecond)
	cancel()
	select {
	case err := <-secondDone:
		if !errors.Is(err, context.Canceled) { t.Fatalf("waiting Close error = %v, want context.Canceled", err) }
	case <-time.After(2 * time.Second):
		t.Fatal("waiting Close did not honor context cancellation")
	}
	if got := len(pool.LifecycleEvents()); got != eventsBeforeWaiter {
		t.Fatalf("canceled waiting Close added lifecycle events: before=%d after=%d", eventsBeforeWaiter, got)
	}
	close(unblock)
	if err := <-firstDone; err != nil { t.Fatalf("first Close: %v", err) }
}


func TestResourcePoolCloseDuringFactoryRollsBackWithoutPublishingLease(t *testing.T) {
	pool := NewResourcePool()
	factoryEntered := make(chan struct{})
	finishFactory := make(chan struct{})
	var cleanupCalls atomic.Int32
	acquireDone := make(chan error, 1)
	go func() {
		_, _, err := pool.Acquire(context.Background(), "close-factory-race", func(context.Context) (any, func(context.Context) error, error) {
			close(factoryEntered)
			<-finishFactory
			return "created", func(context.Context) error {
				cleanupCalls.Add(1)
				return nil
			}, nil
		})
		acquireDone <- err
	}()
	select {
	case <-factoryEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("factory did not start")
	}
	if err := pool.Close(context.Background()); !errors.Is(err, ErrResourcePoolBusy) {
		t.Fatalf("Close during factory = %v, want ErrResourcePoolBusy", err)
	}
	close(finishFactory)
	select {
	case err := <-acquireDone:
		if !errors.Is(err, ErrResourcePoolClosed) { t.Fatalf("Acquire error = %v, want ErrResourcePoolClosed", err) }
	case <-time.After(5 * time.Second):
		t.Fatal("Acquire did not finish after factory")
	}
	if got := cleanupCalls.Load(); got != 1 { t.Fatalf("cleanup calls = %d, want 1", got) }
	if stats := pool.Stats(); stats.Entries != 0 || stats.ActiveLeases != 0 || stats.Creating != 0 {
		t.Fatalf("pool retained a published resource after close race: %+v", stats)
	}
	events := pool.LifecycleEvents()
	if got := events[len(events)-1].To; got != ResourcePoolEntryInvalid {
		t.Fatalf("final lifecycle state = %q, want invalid after successful rollback", got)
	}
}


func TestResourcePoolCloseDuringFactoryPanicRemovesCreatingEntry(t *testing.T) {
	pool := NewResourcePool()
	factoryEntered := make(chan struct{})
	finishFactory := make(chan struct{})
	acquireDone := make(chan error, 1)
	go func() {
		_, _, err := pool.Acquire(context.Background(), "close-factory-panic", func(context.Context) (any, func(context.Context) error, error) {
			close(factoryEntered)
			<-finishFactory
			panic("factory panicked during close")
		})
		acquireDone <- err
	}()
	select {
	case <-factoryEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("factory did not start")
	}
	if err := pool.Close(context.Background()); !errors.Is(err, ErrResourcePoolBusy) {
		t.Fatalf("Close during factory = %v, want ErrResourcePoolBusy", err)
	}
	close(finishFactory)
	select {
	case err := <-acquireDone:
		if err == nil || !strings.Contains(err.Error(), "resource factory panic: factory panicked during close") {
			t.Fatalf("Acquire error = %v, want recovered factory panic", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Acquire did not finish after factory panic")
	}
	if stats := pool.Stats(); stats.Entries != 0 || stats.Creating != 0 || stats.ActiveLeases != 0 {
		t.Fatalf("pool retained creating entry after factory panic: %+v", stats)
	}
	if err := pool.Validate(); err != nil { t.Fatalf("pool Validate after factory panic: %v", err) }
	if err := pool.Close(context.Background()); err != nil {
		t.Fatalf("Close retry after factory panic: %v", err)
	}
	events := pool.LifecycleEvents()
	if got := events[len(events)-1].To; got != ResourcePoolEntryInvalid {
		t.Fatalf("final lifecycle state = %q, want invalid", got)
	}
}

func TestResourcePoolCloseRaceRollbackFailureRemainsRetryable(t *testing.T) {
	pool := NewResourcePool()
	factoryEntered := make(chan struct{})
	finishFactory := make(chan struct{})
	var cleanupCalls atomic.Int32
	acquireDone := make(chan error, 1)
	go func() {
		_, _, err := pool.Acquire(context.Background(), "close-factory-rollback", func(context.Context) (any, func(context.Context) error, error) {
			close(factoryEntered)
			<-finishFactory
			return "created", func(context.Context) error {
				if cleanupCalls.Add(1) == 1 { return errors.New("rollback failed") }
				return nil
			}, nil
		})
		acquireDone <- err
	}()
	select {
	case <-factoryEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("factory did not start")
	}
	if err := pool.Close(context.Background()); !errors.Is(err, ErrResourcePoolBusy) {
		t.Fatalf("Close during factory = %v, want ErrResourcePoolBusy", err)
	}
	close(finishFactory)
	select {
	case err := <-acquireDone:
		if !errors.Is(err, ErrResourcePoolClosed) { t.Fatalf("Acquire error = %v, want ErrResourcePoolClosed", err) }
	case <-time.After(5 * time.Second):
		t.Fatal("Acquire did not finish after factory")
	}
	if stats := pool.Stats(); stats.Entries != 1 || stats.FailedCleanup != 1 || stats.ActiveLeases != 0 {
		t.Fatalf("rollback failure was not retained for retry: %+v", stats)
	}
	events := pool.LifecycleEvents()
	if got := events[len(events)-1].To; got != ResourcePoolEntryCleanupFailed {
		t.Fatalf("final lifecycle state = %q, want cleanup-failed after rollback failure", got)
	}
	if err := pool.RetryCleanup(context.Background(), "close-factory-rollback"); err != nil { t.Fatalf("RetryCleanup: %v", err) }
	if stats := pool.Stats(); stats.Entries != 0 { t.Fatalf("entry remains after retry: %+v", stats) }
	if got := cleanupCalls.Load(); got != 2 { t.Fatalf("cleanup calls = %d, want 2", got) }
}


func TestResourcePoolValidateDetectsReferenceAndCleanupInvariants(t *testing.T) {
	pool := NewResourcePool()
	lease, _, err := pool.Acquire(context.Background(), "valid", func(context.Context) (any, func(context.Context) error, error) {
		return "value", func(context.Context) error { return nil }, nil
	})
	if err != nil { t.Fatal(err) }
	if err := pool.Validate(); err != nil { t.Fatalf("valid pool: %v", err) }
	pool.mu.Lock()
	lease.entry.refs++
	pool.mu.Unlock()
	if err := pool.Validate(); err == nil { t.Fatal("Validate accepted mismatched reference and lease counts") }
	pool.mu.Lock()
	lease.entry.refs--
	lease.entry.cleanup = nil
	pool.mu.Unlock()
	if err := pool.Validate(); err == nil { t.Fatal("Validate accepted active lease without cleanup callback") }
	if err := lease.Release(context.Background()); err == nil { t.Fatal("expected cleanup callback panic/error to be contained") }
	// Restore a valid terminal state for deterministic test teardown.
	pool.mu.Lock()
	delete(pool.entries, "valid")
	pool.mu.Unlock()
	if err := pool.Validate(); err != nil { t.Fatalf("empty pool: %v", err) }
}

func TestResourcePoolValidateAcceptsCreatingAndFailedCleanupStates(t *testing.T) {
	pool := NewResourcePool()
	creating := &resourcePoolEntry{key: "creating", refs: 1, creating: true, changed: make(chan struct{})}
	failed := &resourcePoolEntry{key: "failed", failed: errors.New("cleanup failed"), cleanup: func(context.Context) error { return nil }, changed: make(chan struct{})}
	pool.entries[creating.key] = creating
	pool.entries[failed.key] = failed
	if err := pool.Validate(); err != nil { t.Fatalf("valid transitional states: %v", err) }
}


func TestResourcePoolValidateRejectsImpossibleLifecycleStates(t *testing.T) {
	pool := NewResourcePool()
	cleanup := func(context.Context) error { return nil }
	cases := []struct {
		name string
		entry *resourcePoolEntry
	}{
		{name: "releasing with lease", entry: &resourcePoolEntry{key: "bad-release-lease", refs: 1, releasing: true, cleanup: cleanup, leases: map[uint64]resourceLeaseInfo{1: {}}}},
		{name: "releasing without cleanup", entry: &resourcePoolEntry{key: "bad-release-cleanup", releasing: true}},
		{name: "failed while creating", entry: &resourcePoolEntry{key: "bad-failed-create", creating: true, refs: 1, failed: errors.New("cleanup failed"), cleanup: cleanup}},
		{name: "orphaned zero-reference entry", entry: &resourcePoolEntry{key: "bad-orphan"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pool.entries = map[string]*resourcePoolEntry{tc.entry.key: tc.entry}
			if err := pool.Validate(); err == nil {
				t.Fatalf("Validate accepted invalid lifecycle state: %+v", tc.entry)
			}
		})
	}
	pool.entries = map[string]*resourcePoolEntry{
		"valid-pending": {key: "valid-pending", cleanup: cleanup},
		"valid-release": {key: "valid-release", releasing: true, cleanup: cleanup},
		"valid-retry": {key: "valid-retry", releasing: true, failed: errors.New("previous cleanup failed"), cleanup: cleanup},
	}
	if err := pool.Validate(); err != nil {
		t.Fatalf("valid release/retry states rejected: %v", err)
	}
}


func TestResourcePoolResourceStatusesClassifyLifecycleStates(t *testing.T) {
	pool := NewResourcePool()
	cleanup := func(context.Context) error { return nil }
	pool.entries = map[string]*resourcePoolEntry{
		"creating": {key: "creating", refs: 1, creating: true, changed: make(chan struct{})},
		"active": {key: "active", refs: 1, leases: map[uint64]resourceLeaseInfo{1: {}}, cleanup: cleanup},
		"releasing": {key: "releasing", releasing: true, cleanup: cleanup},
		"failed": {key: "failed", failed: errors.New("cleanup failed"), cleanup: cleanup},
		"retrying": {key: "retrying", releasing: true, failed: errors.New("previous cleanup failed"), cleanup: cleanup},
		"pending": {key: "pending", cleanup: cleanup},
		"invalid": {key: "invalid"},
	}
	pool.nextLeaseID = 1

	statuses := pool.ResourceStatuses()
	if len(statuses) != 7 {
		t.Fatalf("status count = %d, want 6", len(statuses))
	}
	want := map[string]ResourcePoolEntryState{
		"active": ResourcePoolEntryActive,
		"creating": ResourcePoolEntryCreating,
		"failed": ResourcePoolEntryCleanupFailed,
		"invalid": ResourcePoolEntryInvalid,
		"pending": ResourcePoolEntryCleanupPending,
		"releasing": ResourcePoolEntryReleasing,
		"retrying": ResourcePoolEntryCleanupRetrying,
	}
	for i, status := range statuses {
		if i > 0 && statuses[i-1].Key > status.Key {
			t.Fatalf("statuses are not sorted: %q before %q", statuses[i-1].Key, status.Key)
		}
		if expected := want[status.Key]; status.State != expected {
			t.Errorf("%s state = %q, want %q", status.Key, status.State, expected)
		}
	}
	statuses[0].State = ResourcePoolEntryInvalid
	if got := pool.ResourceStatuses()[0].State; got == ResourcePoolEntryInvalid {
		t.Fatal("returned status snapshot aliases pool state")
	}
}


func TestResourcePoolRetryCleanupDoesNotRetryReusedKeyAfterConcurrentRecovery(t *testing.T) {
	pool := NewResourcePool()
	var calls atomic.Int32
	entered := make(chan struct{})
	unblock := make(chan struct{})
	lease, _, err := pool.Acquire(context.Background(), "reused", func(context.Context) (any, func(context.Context) error, error) {
		return "old", func(context.Context) error {
			if calls.Add(1) == 1 { return errors.New("initial cleanup failure") }
			close(entered)
			<-unblock
			return nil
		}, nil
	})
	if err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); err == nil { t.Fatal("expected initial cleanup failure") }

	firstDone := make(chan error, 1)
	go func() { firstDone <- pool.RetryCleanup(context.Background(), "reused") }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("first retry did not enter cleanup")
	}
	secondDone := make(chan error, 1)
	go func() { secondDone <- pool.RetryCleanup(context.Background(), "reused") }()
	// Allow the second retry to observe the in-progress release and wait on
	// the original entry's change signal before replacing the key.
	time.Sleep(20 * time.Millisecond)

	pool.mu.Lock()
	newEntry := &resourcePoolEntry{
		key: "reused", value: "new", refs: 1,
		cleanup: func(context.Context) error { return nil },
		leases: make(map[uint64]resourceLeaseInfo),
		changed: make(chan struct{}),
	}
	pool.entries["reused"] = newEntry
	pool.mu.Unlock()
	close(unblock)
	if err := <-firstDone; err != nil { t.Fatalf("first retry: %v", err) }
	select {
	case err := <-secondDone:
		if err != nil { t.Fatalf("second retry against replaced key = %v, want nil", err) }
	case <-time.After(5 * time.Second):
		t.Fatal("second retry did not wake after original entry completed")
	}
	if got := calls.Load(); got != 2 { t.Fatalf("old cleanup calls = %d, want 2", got) }
	if pool.entries["reused"] != newEntry { t.Fatal("concurrent retry changed the new resource entry") }
}

type retryObservedContext struct {
	context.Context
	errCalls  atomic.Int32
	secondErr chan struct{}
}

func (c *retryObservedContext) Err() error {
	if c.errCalls.Add(1) == 2 {
		close(c.secondErr)
	}
	return c.Context.Err()
}

func TestResourcePoolRetryCleanupChecksCancellationAfterLockWait(t *testing.T) {
	pool := NewResourcePool()
	entry := &resourcePoolEntry{
		key: "cancel-lock-wait", refs: 0,
		failed: errors.New("previous cleanup failed"),
		changed: make(chan struct{}),
	}
	var cleanupCalls atomic.Int32
	entry.cleanup = func(context.Context) error {
		cleanupCalls.Add(1)
		return nil
	}
	pool.entries[entry.key] = entry

	base, cancel := context.WithCancel(context.Background())
	defer cancel()
	ctx := &retryObservedContext{Context: base, secondErr: make(chan struct{})}
	done := make(chan error, 1)
	pool.mu.Lock()
	go func() { done <- pool.RetryCleanup(ctx, entry.key) }()
	// The second Err call is the loop-level check. Holding mu ensures the
	// caller is blocked before its under-lock cancellation check.
	select {
	case <-ctx.secondErr:
	case <-time.After(5 * time.Second):
		pool.mu.Unlock()
		t.Fatal("RetryCleanup did not reach the mutex acquisition")
	}
	cancel()
	pool.mu.Unlock()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("RetryCleanup error = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("RetryCleanup did not return after cancellation")
	}
	if got := cleanupCalls.Load(); got != 0 {
		t.Fatalf("cleanup calls after lock-wait cancellation = %d, want 0", got)
	}
}

func TestResourcePoolRetryCleanupCancellationWinsOverCreationNotification(t *testing.T) {
	pool := NewResourcePool()
	creating := &resourcePoolEntry{
		key: "cancel-wait", refs: 1, creating: true,
		changed: make(chan struct{}),
	}
	pool.entries[creating.key] = creating
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var cleanupCalls atomic.Int32
	done := make(chan error, 1)
	go func() { done <- pool.RetryCleanup(ctx, creating.key) }()
	// Ensure RetryCleanup has entered its wait on the creating entry.
	time.Sleep(20 * time.Millisecond)

	pool.mu.Lock()
	creating.creating = false
	creating.refs = 0
	creating.failed = errors.New("creation rollback cleanup failed")
	creating.cleanup = func(context.Context) error {
		cleanupCalls.Add(1)
		return nil
	}
	cancel()
	signalResourcePoolEntry(creating)
	pool.mu.Unlock()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("RetryCleanup error = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("RetryCleanup did not return after cancellation and notification")
	}
	if got := cleanupCalls.Load(); got != 0 {
		t.Fatalf("cleanup calls after cancellation = %d, want 0", got)
	}
	if state := resourcePoolEntryState(creating); state != ResourcePoolEntryCleanupFailed {
		t.Fatalf("entry state = %q, want cleanup_failed", state)
	}
}

func TestResourcePoolRetryCleanupDoesNotFollowReusedKeyAfterCreationWait(t *testing.T) {
	pool := NewResourcePool()
	creating := &resourcePoolEntry{
		key: "creating-reused", refs: 1, creating: true,
		changed: make(chan struct{}),
	}
	pool.entries[creating.key] = creating
	done := make(chan error, 1)
	go func() { done <- pool.RetryCleanup(context.Background(), creating.key) }()
	// Give RetryCleanup an opportunity to capture the creating entry and wait.
	time.Sleep(20 * time.Millisecond)

	var cleanupCalls atomic.Int32
	replacement := &resourcePoolEntry{
		key: creating.key, failed: errors.New("replacement cleanup failed"),
		cleanup: func(context.Context) error { cleanupCalls.Add(1); return nil },
		changed: make(chan struct{}),
	}
	pool.mu.Lock()
	pool.entries[creating.key] = replacement
	signalResourcePoolEntry(creating)
	pool.mu.Unlock()

	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "changed while waiting for creation") {
			t.Fatalf("RetryCleanup error = %v, want replaced-creation error", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("RetryCleanup did not wake after creation entry was replaced")
	}
	if got := cleanupCalls.Load(); got != 0 {
		t.Fatalf("replacement cleanup calls = %d, want 0", got)
	}
	if pool.entries[creating.key] != replacement {
		t.Fatal("RetryCleanup modified the replacement entry")
	}
}

func TestResourcePoolResourceStatusesFollowCleanupRetryTransitions(t *testing.T) {
	pool := NewResourcePool()
	var calls atomic.Int32
	entered := make(chan struct{})
	unblock := make(chan struct{})
	lease, _, err := pool.Acquire(context.Background(), "transition", func(context.Context) (any, func(context.Context) error, error) {
		return "value", func(context.Context) error {
			switch calls.Add(1) {
			case 1:
				return errors.New("initial cleanup failure")
			case 2:
				close(entered)
				<-unblock
				return nil
			default:
				return nil
			}
		}, nil
	})
	if err != nil { t.Fatal(err) }
	assertState := func(want ResourcePoolEntryState) {
		t.Helper()
		statuses := pool.ResourceStatuses()
		if len(statuses) != 1 || statuses[0].State != want {
			t.Fatalf("statuses = %+v, want state %q", statuses, want)
		}
	}
	assertState(ResourcePoolEntryActive)
	if err := lease.Release(context.Background()); err == nil {
		t.Fatal("expected initial cleanup failure")
	}
	assertState(ResourcePoolEntryCleanupFailed)

	retryDone := make(chan error, 1)
	go func() { retryDone <- pool.RetryCleanup(context.Background(), "transition") }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("retry cleanup did not start")
	}
	assertState(ResourcePoolEntryCleanupRetrying)
	close(unblock)
	if err := <-retryDone; err != nil { t.Fatalf("RetryCleanup: %v", err) }
	if statuses := pool.ResourceStatuses(); len(statuses) != 0 {
		t.Fatalf("statuses after successful retry = %+v, want empty", statuses)
	}
}


func TestResourcePoolLifecycleEventsRecordCleanupRetry(t *testing.T) {
	pool := NewResourcePool()
	var calls atomic.Int32
	lease, _, err := pool.Acquire(context.Background(), "events", func(context.Context) (any, func(context.Context) error, error) {
		return "value", func(context.Context) error {
			if calls.Add(1) == 1 {
				return errors.New("first cleanup failed")
			}
			return nil
		}, nil
	})
	if err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); err == nil { t.Fatal("expected cleanup failure") }
	if err := pool.RetryCleanup(context.Background(), "events"); err != nil { t.Fatalf("RetryCleanup: %v", err) }

	events := pool.LifecycleEvents()
	want := []struct { from, to ResourcePoolEntryState }{
		{ResourcePoolEntryInvalid, ResourcePoolEntryCreating},
		{ResourcePoolEntryCreating, ResourcePoolEntryActive},
		{ResourcePoolEntryActive, ResourcePoolEntryReleasing},
		{ResourcePoolEntryReleasing, ResourcePoolEntryCleanupFailed},
		{ResourcePoolEntryCleanupFailed, ResourcePoolEntryCleanupRetrying},
		{ResourcePoolEntryCleanupRetrying, ResourcePoolEntryInvalid},
	}
	if len(events) != len(want) { t.Fatalf("event count = %d, want %d: %+v", len(events), len(want), events) }
	for i, expected := range want {
		if events[i].Key != "events" || events[i].From != expected.from || events[i].To != expected.to {
			t.Errorf("event[%d] = %+v, want %s -> %s", i, events[i], expected.from, expected.to)
		}
		if events[i].Sequence != uint64(i+1) { t.Errorf("event[%d] sequence = %d", i, events[i].Sequence) }
	}
	if events[3].Error == "" { t.Fatal("failed cleanup event must retain its error") }
	events[0].Key = "mutated"
	if got := pool.LifecycleEvents()[0].Key; got != "events" { t.Fatal("event snapshot aliases internal history") }
}

func TestResourcePoolLifecycleEventsAreBounded(t *testing.T) {
	pool := NewResourcePool()
	for i := 0; i < defaultResourcePoolEventLimit; i++ {
		pool.mu.Lock()
		pool.recordLifecycleEventLocked("bounded", ResourcePoolEntryInvalid, ResourcePoolEntryCreating, nil)
		pool.mu.Unlock()
	}
	events := pool.LifecycleEvents()
	if len(events) != defaultResourcePoolEventLimit {
		t.Fatalf("event history length = %d, want %d", len(events), defaultResourcePoolEventLimit)
	}
	if events[0].Sequence != 1 || events[len(events)-1].Sequence != defaultResourcePoolEventLimit {
		t.Fatalf("unexpected retained event sequence range: first=%d last=%d", events[0].Sequence, events[len(events)-1].Sequence)
	}
	pool.mu.Lock()
	pool.recordLifecycleEventLocked("bounded", ResourcePoolEntryCreating, ResourcePoolEntryActive, nil)
	pool.mu.Unlock()
	events = pool.LifecycleEvents()
	if len(events) != defaultResourcePoolEventLimit || events[0].Sequence != 2 || events[len(events)-1].Sequence != defaultResourcePoolEventLimit+1 {
		t.Fatalf("history did not evict oldest event: first=%d last=%d len=%d", events[0].Sequence, events[len(events)-1].Sequence, len(events))
	}
}

func TestResourcePoolCloseDetectsCleanupFailureFromConcurrentLeaseRelease(t *testing.T) {
	pool := NewResourcePool()
	var triggerCalls, activeCalls atomic.Int32
	var activeLease *ResourceLease

	triggerLease, _, err := pool.Acquire(context.Background(), "a-trigger", func(context.Context) (any, func(context.Context) error, error) {
		return "trigger", func(context.Context) error {
			if triggerCalls.Add(1) == 1 {
				return errors.New("initial trigger cleanup failure")
			}
			if err := activeLease.Release(context.Background()); err == nil {
				return errors.New("expected concurrent active cleanup failure")
			}
			return nil
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	activeLease, _, err = pool.Acquire(context.Background(), "b-active", func(context.Context) (any, func(context.Context) error, error) {
		return "active", func(context.Context) error {
			if activeCalls.Add(1) == 1 {
				return errors.New("active cleanup failed during pool close")
			}
			return nil
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := triggerLease.Release(context.Background()); err == nil {
		t.Fatal("expected initial trigger cleanup failure")
	}

	err = pool.Close(context.Background())
	if !errors.Is(err, ErrResourcePoolBusy) {
		t.Fatalf("pool Close error = %v, want ErrResourcePoolBusy for newly failed cleanup", err)
	}
	statuses := pool.ResourceStatuses()
	if len(statuses) != 1 || statuses[0].Key != "b-active" || statuses[0].State != ResourcePoolEntryCleanupFailed {
		t.Fatalf("statuses after Close = %+v, want failed active cleanup retained", statuses)
	}
	if got := activeCalls.Load(); got != 1 {
		t.Fatalf("active cleanup calls after first Close = %d, want 1", got)
	}
	if err := pool.Close(context.Background()); err != nil {
		t.Fatalf("pool Close retry: %v", err)
	}
	if got := activeCalls.Load(); got != 2 {
		t.Fatalf("active cleanup calls after retry = %d, want 2", got)
	}
	if err := pool.Validate(); err != nil {
		t.Fatalf("pool invariants after retry: %v", err)
	}
}


func TestResourcePoolCloseContainsCleanupPanicAndContinues(t *testing.T) {
	pool := NewResourcePool()
	var panicCalls, laterCalls atomic.Int32

	panicLease, _, err := pool.Acquire(context.Background(), "a-panic", func(context.Context) (any, func(context.Context) error, error) {
		return "panic-resource", func(context.Context) error {
			switch panicCalls.Add(1) {
			case 1:
				return errors.New("initial panic-resource cleanup failure")
			case 2:
				panic("cleanup panic during pool close")
			default:
				return nil
			}
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	laterLease, _, err := pool.Acquire(context.Background(), "b-later", func(context.Context) (any, func(context.Context) error, error) {
		return "later-resource", func(context.Context) error {
			if laterCalls.Add(1) == 1 {
				return errors.New("initial later-resource cleanup failure")
			}
			return nil
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := panicLease.Release(context.Background()); err == nil {
		t.Fatal("expected initial panic-resource cleanup failure")
	}
	if err := laterLease.Release(context.Background()); err == nil {
		t.Fatal("expected initial later-resource cleanup failure")
	}

	err = pool.Close(context.Background())
	if err == nil || !strings.Contains(err.Error(), "cleanup panic during pool close") {
		t.Fatalf("pool Close error = %v, want recovered cleanup panic", err)
	}
	if got := panicCalls.Load(); got != 2 {
		t.Fatalf("panic-resource cleanup calls after Close = %d, want 2", got)
	}
	if got := laterCalls.Load(); got != 2 {
		t.Fatalf("later-resource cleanup calls after panic = %d, want Close to continue and clean it", got)
	}
	statuses := pool.ResourceStatuses()
	if len(statuses) != 1 || statuses[0].Key != "a-panic" || statuses[0].State != ResourcePoolEntryCleanupFailed {
		t.Fatalf("statuses after panic-isolated Close = %+v, want only panic resource retained", statuses)
	}
	if err := pool.Validate(); err != nil {
		t.Fatalf("pool invariants after panic-isolated Close: %v", err)
	}

	if err := pool.Close(context.Background()); err != nil {
		t.Fatalf("pool Close retry after recovered panic: %v", err)
	}
	if got := panicCalls.Load(); got != 3 {
		t.Fatalf("panic-resource cleanup calls after retry = %d, want 3", got)
	}
	if got := laterCalls.Load(); got != 2 {
		t.Fatalf("later-resource cleanup calls after retry = %d, want no duplicate cleanup", got)
	}
	if stats := pool.Stats(); stats.Entries != 0 || stats.FailedCleanup != 0 {
		t.Fatalf("pool stats after panic recovery = %+v, want fully drained", stats)
	}
	if err := pool.Validate(); err != nil {
		t.Fatalf("pool invariants after panic recovery: %v", err)
	}
}


func TestResourcePoolNilEntryDiagnosticsAndClose(t *testing.T) {
	pool := NewResourcePool()
	pool.mu.Lock()
	pool.entries["corrupt"] = nil
	pool.mu.Unlock()
	stats := pool.Stats()
	if stats.Entries != 1 || stats.ActiveLeases != 0 || stats.Closed { t.Fatalf("Stats with nil entry = %+v, want one registered entry and no active leases", stats) }
	if leaks := pool.Leaks(0); len(leaks) != 0 { t.Fatalf("Leaks with nil entry = %+v, want no leases", leaks) }
	statuses := pool.ResourceStatuses()
	if len(statuses) != 1 || statuses[0].Key != "corrupt" || statuses[0].State != ResourcePoolEntryInvalid { t.Fatalf("ResourceStatuses with nil entry = %+v, want invalid status", statuses) }
	err := pool.Close(context.Background())
	if err == nil || !strings.Contains(err.Error(), `resource "corrupt" has a nil entry`) { t.Fatalf("Close error = %v, want nil-entry diagnostic", err) }
	if !pool.Stats().Closed { t.Fatal("pool should remain closed after reporting invalid entry") }
	if err := pool.Validate(); err == nil || !strings.Contains(err.Error(), `resource "corrupt" has a nil entry`) { t.Fatalf("Validate error = %v, want nil-entry invariant diagnostic", err) }
}


func TestResourcePoolAcquireRejectsNilEntryWithoutReplacingIt(t *testing.T) {
	pool := NewResourcePool()
	pool.mu.Lock()
	pool.entries["corrupt"] = nil
	pool.mu.Unlock()
	var creates atomic.Int32
	lease, value, err := pool.Acquire(context.Background(), "corrupt", func(context.Context) (any, func(context.Context) error, error) {
		creates.Add(1)
		return "unexpected", func(context.Context) error { return nil }, nil
	})
	if err == nil || !strings.Contains(err.Error(), `resource "corrupt" has a nil entry`) { t.Fatalf("Acquire error = %v, want nil-entry diagnostic", err) }
	if lease != nil || value != nil { t.Fatalf("Acquire returned lease=%v value=%v, want nil", lease, value) }
	if got := creates.Load(); got != 0 { t.Fatalf("factory calls = %d, want 0", got) }
	pool.mu.Lock()
	entry, exists := pool.entries["corrupt"]
	pool.mu.Unlock()
	if !exists || entry != nil { t.Fatalf("corrupt entry after Acquire = (%v, %v), want preserved nil entry", entry, exists) }
}


func TestResourcePoolRetryCleanupRejectsNilEntry(t *testing.T) {
	pool := NewResourcePool()
	pool.mu.Lock()
	pool.entries["corrupt"] = nil
	pool.mu.Unlock()
	var cleanups atomic.Int32
	err := pool.RetryCleanup(context.Background(), "corrupt")
	if err == nil || !strings.Contains(err.Error(), `resource "corrupt" has a nil entry`) { t.Fatalf("RetryCleanup error = %v, want nil-entry diagnostic", err) }
	if got := cleanups.Load(); got != 0 { t.Fatalf("cleanup calls = %d, want 0", got) }
	pool.mu.Lock()
	entry, exists := pool.entries["corrupt"]
	pool.mu.Unlock()
	if !exists || entry != nil { t.Fatalf("corrupt entry after RetryCleanup = (%v, %v), want preserved nil entry", entry, exists) }
}


func TestResourcePoolRejectsMismatchedEntryKeys(t *testing.T) {
	pool := NewResourcePool()
	pool.mu.Lock()
	pool.entries["registered"] = &resourcePoolEntry{key: "different", leases: make(map[uint64]resourceLeaseInfo)}
	pool.entries["retry"] = &resourcePoolEntry{key: "different-retry", failed: errors.New("cleanup failed"), cleanup: func(context.Context) error { return nil }, leases: make(map[uint64]resourceLeaseInfo)}
	pool.mu.Unlock()

	var factories atomic.Int32
	lease, value, err := pool.Acquire(context.Background(), "registered", func(context.Context) (any, func(context.Context) error, error) {
		factories.Add(1)
		return "unexpected", func(context.Context) error { return nil }, nil
	})
	if err == nil || !strings.Contains(err.Error(), `resource map key "registered" does not match entry key "different"`) { t.Fatalf("Acquire error = %v, want key-mismatch diagnostic", err) }
	if lease != nil || value != nil { t.Fatalf("Acquire returned lease=%v value=%v, want nil", lease, value) }
	if got := factories.Load(); got != 0 { t.Fatalf("factory calls = %d, want 0", got) }

	err = pool.RetryCleanup(context.Background(), "retry")
	if err == nil || !strings.Contains(err.Error(), `resource map key "retry" does not match entry key "different-retry"`) { t.Fatalf("RetryCleanup error = %v, want key-mismatch diagnostic", err) }
	pool.mu.Lock()
	acquireEntry, acquireExists := pool.entries["registered"]
	retryEntry, retryExists := pool.entries["retry"]
	pool.mu.Unlock()
	if !acquireExists || acquireEntry == nil || acquireEntry.key != "different" { t.Fatalf("Acquire corrupted entry was changed: (%+v, %v)", acquireEntry, acquireExists) }
	if !retryExists || retryEntry == nil || retryEntry.key != "different-retry" { t.Fatalf("RetryCleanup corrupted entry was changed: (%+v, %v)", retryEntry, retryExists) }
}


func TestResourceLeaseReleaseRejectsMismatchedEntryKey(t *testing.T) {
	pool := NewResourcePool()
	lease, _, err := pool.Acquire(context.Background(), "original", func(context.Context) (any, func(context.Context) error, error) {
		return "value", func(context.Context) error { return nil }, nil
	})
	if err != nil { t.Fatalf("Acquire: %v", err) }

	pool.mu.Lock()
	entry := pool.entries["original"]
	delete(pool.entries, "original")
	pool.entries["relocated"] = entry
	pool.mu.Unlock()

	err = lease.Release(context.Background())
	if err == nil || !strings.Contains(err.Error(), `resource map key "relocated" does not match entry key "original"`) {
		t.Fatalf("Release error = %v, want mismatched-key diagnostic", err)
	}
	pool.mu.Lock()
	got := pool.entries["relocated"]
	refs := entry.refs
	_, leaseExists := entry.leases[lease.leaseID]
	pool.mu.Unlock()
	if got != entry || refs != 1 || !leaseExists {
		t.Fatalf("corrupt entry changed after rejected release: entry=%p refs=%d leaseExists=%v", got, refs, leaseExists)
	}
}


func TestResourcePoolCloseRejectsMismatchedEntryKey(t *testing.T) {
	pool := NewResourcePool()
	var cleanups atomic.Int32
	pool.mu.Lock()
	pool.entries["registered"] = &resourcePoolEntry{
		key: "different", value: "value", cleanup: func(context.Context) error { cleanups.Add(1); return nil },
		refs: 0, leases: make(map[uint64]resourceLeaseInfo),
	}
	pool.mu.Unlock()

	err := pool.Close(context.Background())
	if err == nil || !strings.Contains(err.Error(), `resource map key "registered" does not match entry key "different"`) {
		t.Fatalf("Close error = %v, want key-mismatch diagnostic", err)
	}
	if got := cleanups.Load(); got != 0 { t.Fatalf("cleanup calls = %d, want 0", got) }
	pool.mu.Lock()
	entry, exists := pool.entries["registered"]
	closed := pool.closed
	pool.mu.Unlock()
	if !exists || entry == nil || entry.key != "different" { t.Fatalf("corrupt entry changed: (%+v, %v)", entry, exists) }
	if !closed { t.Fatal("pool should remain closed after rejected shutdown") }
}


// Relocated entries must be visible as invalid diagnostics, not attributed to
// the resource identity recorded inside the entry.
func TestResourcePoolDiagnosticsRejectMismatchedEntryKeys(t *testing.T) {
	pool := NewResourcePool()
	lease, _, err := pool.AcquireOwned(context.Background(), "original", "worker", func(context.Context) (any, func(context.Context) error, error) {
		return "value", func(context.Context) error { return nil }, nil
	})
	if err != nil {
		t.Fatalf("AcquireOwned: %v", err)
	}

	pool.mu.Lock()
	entry := pool.entries["original"]
	delete(pool.entries, "original")
	pool.entries["relocated"] = entry
	pool.mu.Unlock()

	statuses := pool.ResourceStatuses()
	if len(statuses) != 1 {
		t.Fatalf("ResourceStatuses = %+v, want one status", statuses)
	}
	status := statuses[0]
	if status.Key != "relocated" || status.State != ResourcePoolEntryInvalid {
		t.Fatalf("ResourceStatuses = %+v, want invalid status under actual map key", status)
	}
	if want := `resource map key "relocated" does not match entry key "original"`; status.Failure != want {
		t.Fatalf("status failure = %q, want %q", status.Failure, want)
	}
	if leaks := pool.Leaks(0); len(leaks) != 0 {
		t.Fatalf("Leaks = %+v, want corrupted identity excluded", leaks)
	}

	// Diagnostics are read-only: the lease still owns its original entry and
	// reports the corruption rather than releasing the relocated resource.
	if err := lease.Release(context.Background()); err == nil || !strings.Contains(err.Error(), `resource map key "relocated" does not match entry key "original"`) {
		t.Fatalf("Release error = %v, want mismatched-key diagnostic", err)
	}
}


func TestResourcePoolDiagnosticsReportNilEntryFailure(t *testing.T) {
	pool := NewResourcePool()
	pool.mu.Lock()
	pool.entries["broken"] = nil
	pool.mu.Unlock()

	statuses := pool.ResourceStatuses()
	if len(statuses) != 1 || statuses[0].Key != "broken" ||
		statuses[0].State != ResourcePoolEntryInvalid ||
		statuses[0].Failure != `resource "broken" has a nil entry` {
		t.Fatalf("resource statuses = %+v, want invalid nil-entry status with diagnostic", statuses)
	}
	if err := pool.Validate(); err == nil || !strings.Contains(err.Error(), `resource "broken" has a nil entry`) {
		t.Fatalf("Validate error = %v, want matching nil-entry diagnostic", err)
	}
}


func TestResourcePoolStatsCountInvalidEntries(t *testing.T) {
	pool := NewResourcePool()
	pool.mu.Lock()
	pool.entries["nil-entry"] = nil
	pool.entries["relocated"] = &resourcePoolEntry{key: "actual-key", leases: make(map[uint64]resourceLeaseInfo)}
	pool.entries["valid"] = &resourcePoolEntry{key: "valid", cleanup: func(context.Context) error { return nil }, leases: make(map[uint64]resourceLeaseInfo)}
	pool.entries["bad-refs"] = &resourcePoolEntry{key: "bad-refs", refs: 1, leases: make(map[uint64]resourceLeaseInfo)}
	pool.mu.Unlock()

	stats := pool.Stats()
	if stats.Entries != 4 || stats.InvalidEntries != 3 {
		t.Fatalf("pool stats = %+v, want three entries including two invalid entries", stats)
	}
}


func TestResourcePoolStatsInvalidEntriesMatchValidate(t *testing.T) {
	pool := NewResourcePool()
	pool.mu.Lock()
	pool.entries["bad-refs"] = &resourcePoolEntry{key: "bad-refs", refs: 2, leases: make(map[uint64]resourceLeaseInfo)}
	pool.mu.Unlock()
	if err := pool.Validate(); err == nil { t.Fatal("Validate should reject reference/lease mismatch") }
	if stats := pool.Stats(); stats.InvalidEntries != 1 {
		t.Fatalf("InvalidEntries = %d, want 1 for the same invariant rejected by Validate", stats.InvalidEntries)
	}
}


func TestResourcePoolStatusesReportValidationFailures(t *testing.T) {
	pool := NewResourcePool()
	pool.mu.Lock()
	pool.entries["bad-refs"] = &resourcePoolEntry{key: "bad-refs", refs: 2, leases: make(map[uint64]resourceLeaseInfo)}
	pool.entries["bad-lease-id"] = &resourcePoolEntry{key: "bad-lease-id", refs: 1, leases: map[uint64]resourceLeaseInfo{99: {owner: "worker"}}}
	pool.nextLeaseID = 1
	pool.mu.Unlock()

	statuses := pool.ResourceStatuses()
	if len(statuses) != 2 { t.Fatalf("statuses = %+v, want two entries", statuses) }
	for _, status := range statuses {
		if status.State != ResourcePoolEntryInvalid || status.Failure == "" {
			t.Errorf("status for %q = %+v, want invalid state and validation failure", status.Key, status)
		}
	}
	if err := pool.Validate(); err == nil { t.Fatal("Validate should reject the same entries") }
}


func TestResourcePoolStatusValidationFailuresAreDeterministic(t *testing.T) {
	pool := NewResourcePool()
	pool.mu.Lock()
	pool.entries["bad-leases"] = &resourcePoolEntry{
		key:   "bad-leases",
		refs:  3,
		cleanup: func(context.Context) error { return nil },
		leases: map[uint64]resourceLeaseInfo{
			99: {owner: "late"},
			42: {owner: "early"},
		},
	}
	pool.nextLeaseID = 1
	pool.mu.Unlock()

	first := pool.ResourceStatuses()
	if len(first) != 1 {
		t.Fatalf("statuses = %+v, want one entry", first)
	}
	if !first[0].HasCleanup {
		t.Fatalf("test fixture lost its cleanup callback before validation: status=%+v", first[0])
	}
	for i := 0; i < 20; i++ {
		got := pool.ResourceStatuses()
		if len(got) != 1 || got[0].Failure != first[0].Failure {
			t.Fatalf("status failure changed between snapshots: first=%q got=%+v", first[0].Failure, got)
		}
	}
	want := `resource "bad-leases" reference count 3 does not match lease records 2` + "\n" +
		`resource "bad-leases" has invalid lease id 42` + "\n" +
		`resource "bad-leases" has invalid lease id 99`
	if first[0].Failure != want {
		t.Fatalf("Failure = %q, want deterministic ordered diagnostics %q", first[0].Failure, want)
	}
}


func TestResourcePoolStatusesPreserveCleanupFailureAlongsideInvariantFailures(t *testing.T) {
	pool := NewResourcePool()
	pool.mu.Lock()
	pool.entries["failed-active"] = &resourcePoolEntry{
		key: "failed-active",
		refs: 1,
		leases: map[uint64]resourceLeaseInfo{1: {}},
		cleanup: func(context.Context) error { return nil },
		failed: errors.New("original cleanup failure"),
	}
	pool.nextLeaseID = 1
	pool.mu.Unlock()

	statuses := pool.ResourceStatuses()
	if len(statuses) != 1 || statuses[0].State != ResourcePoolEntryInvalid {
		t.Fatalf("statuses = %+v, want one invalid entry", statuses)
	}
	for _, want := range []string{
		`resource "failed-active" has failed cleanup with 1 active references`,
		"cleanup failure: original cleanup failure",
	} {
		if !strings.Contains(statuses[0].Failure, want) {
			t.Errorf("Failure = %q, want it to contain %q", statuses[0].Failure, want)
		}
	}
}


func TestResourcePoolRetryCleanupRejectsMissingCallback(t *testing.T) {
	pool := NewResourcePool()
	entry := &resourcePoolEntry{
		key: "broken", refs: 0, failed: errors.New("previous cleanup failure"),
		leases: make(map[uint64]resourceLeaseInfo), changed: make(chan struct{}),
	}
	pool.entries[entry.key] = entry

	err := pool.RetryCleanup(context.Background(), entry.key)
	if err == nil || !strings.Contains(err.Error(), "has failed cleanup but no cleanup callback") {
		t.Fatalf("RetryCleanup error = %v, want missing-cleanup invariant diagnostic", err)
	}
	if entry.releasing || entry.failed == nil {
		t.Fatalf("entry changed after rejected retry: %+v", entry)
	}
	if err := pool.Validate(); err == nil || !strings.Contains(err.Error(), "has failed cleanup but no cleanup callback") {
		t.Fatalf("Validate error = %v, want matching invariant diagnostic", err)
	}
}

func TestResourcePoolCloseSkipsCorruptEntriesAndContinues(t *testing.T) {
	pool := NewResourcePool()
	broken := &resourcePoolEntry{
		key: "a-broken", refs: 0, failed: errors.New("previous cleanup failure"),
		leases: make(map[uint64]resourceLeaseInfo), changed: make(chan struct{}),
	}
	var validCleanupCalls atomic.Int32
	valid := &resourcePoolEntry{
		key: "b-valid", refs: 0, leases: make(map[uint64]resourceLeaseInfo),
		changed: make(chan struct{}),
		cleanup: func(context.Context) error { validCleanupCalls.Add(1); return nil },
	}
	pool.entries[broken.key] = broken
	pool.entries[valid.key] = valid

	err := pool.Close(context.Background())
	if err == nil || !strings.Contains(err.Error(), "has failed cleanup but no cleanup callback") {
		t.Fatalf("Close error = %v, want missing-cleanup invariant diagnostic", err)
	}
	if got := validCleanupCalls.Load(); got != 1 {
		t.Fatalf("valid cleanup calls = %d, want 1 despite neighboring corrupt entry", got)
	}
	if stats := pool.Stats(); !stats.Closed || stats.Entries != 1 || stats.FailedCleanup != 1 || stats.InvalidEntries != 1 {
		t.Fatalf("stats after Close = %+v, want only corrupt entry retained", stats)
	}
	if broken.releasing || broken.failed == nil {
		t.Fatalf("corrupt entry changed after Close: %+v", broken)
	}
	if err := pool.Validate(); err == nil || !strings.Contains(err.Error(), "has failed cleanup but no cleanup callback") {
		t.Fatalf("Validate after Close error = %v, want retained invariant diagnostic", err)
	}
}


func TestResourceLeaseReleaseRetainsMissingCleanupForRepair(t *testing.T) {
	pool := NewResourcePool()
	var cleanupCalls atomic.Int32
	lease, _, err := pool.Acquire(context.Background(), "missing-release-cleanup", func(context.Context) (any, func(context.Context) error, error) {
		return "value", func(context.Context) error { cleanupCalls.Add(1); return nil }, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	pool.mu.Lock()
	entry := pool.entries["missing-release-cleanup"]
	entry.cleanup = nil
	pool.mu.Unlock()

	err = lease.Release(context.Background())
	if err == nil || !strings.Contains(err.Error(), "has active leases but no cleanup callback") {
		t.Fatalf("Release error = %v, want missing-cleanup invariant diagnostic", err)
	}
	if got := cleanupCalls.Load(); got != 0 {
		t.Fatalf("cleanup calls = %d, want no callback invocation", got)
	}
	if stats := pool.Stats(); stats.Entries != 1 || stats.FailedCleanup != 1 || stats.ActiveLeases != 0 || stats.InvalidEntries != 1 {
		t.Fatalf("stats after rejected release = %+v", stats)
	}

	pool.mu.Lock()
	entry.cleanup = func(context.Context) error { cleanupCalls.Add(1); return nil }
	pool.mu.Unlock()
	if err := pool.RetryCleanup(context.Background(), "missing-release-cleanup"); err != nil {
		t.Fatalf("RetryCleanup after callback repair: %v", err)
	}
	if got := cleanupCalls.Load(); got != 1 {
		t.Fatalf("cleanup calls after repair = %d, want 1", got)
	}
	if stats := pool.Stats(); stats.Entries != 0 || stats.FailedCleanup != 0 {
		t.Fatalf("stats after repaired cleanup = %+v", stats)
	}
}


func TestResourceLeaseReleaseMissingCleanupWithMultipleLeases(t *testing.T) {
	pool := NewResourcePool()
	factory := func(context.Context) (any, func(context.Context) error, error) {
		return "shared", func(context.Context) error { return nil }, nil
	}
	first, _, err := pool.Acquire(context.Background(), "shared", factory)
	if err != nil { t.Fatal(err) }
	second, _, err := pool.Acquire(context.Background(), "shared", factory)
	if err != nil { t.Fatal(err) }

	pool.mu.Lock()
	entry := pool.entries["shared"]
	entry.cleanup = nil
	pool.mu.Unlock()

	for i, lease := range []*ResourceLease{first, second} {
		err := lease.Release(context.Background())
		if err == nil || !strings.Contains(err.Error(), "has active leases but no cleanup callback") {
			t.Fatalf("Release %d error = %v, want missing-callback invariant", i+1, err)
		}
		stats := pool.Stats()
		wantActive := 1 - i
		wantFailed := i
		if stats.ActiveLeases != wantActive || stats.FailedCleanup != wantFailed || stats.Entries != 1 {
			t.Fatalf("stats after release %d = %+v, want active=%d failed=%d entries=1", i+1, stats, wantActive, wantFailed)
		}
	}

	if entry.failed == nil || !strings.Contains(entry.failed.Error(), "cleanup callback is missing") ||
		strings.Contains(entry.failed.Error(), "active leases") {
		t.Fatalf("final retained failure = %v, want current repair diagnostic without stale lease count", entry.failed)
	}
	if err := pool.Validate(); err == nil || !strings.Contains(err.Error(), "has failed cleanup but no cleanup callback") {
		t.Fatalf("Validate error = %v, want retained missing-callback invariant", err)
	}

	pool.mu.Lock()
	entry.cleanup = func(context.Context) error { return nil }
	pool.mu.Unlock()
	if err := pool.RetryCleanup(context.Background(), "shared"); err != nil {
		t.Fatalf("RetryCleanup after callback repair: %v", err)
	}
	if stats := pool.Stats(); stats.Entries != 0 || stats.ActiveLeases != 0 || stats.FailedCleanup != 0 {
		t.Fatalf("stats after recovery = %+v, want empty pool", stats)
	}
}


func TestResourcePoolNestedDetachedCleanupMarkerDoesNotDetachAncestor(t *testing.T) {
	pool := NewResourcePool()
	dependencyErr := errors.New("nested dependency cleanup failed")
	var cleanupCalls atomic.Int32
	lease, _, err := pool.Acquire(context.Background(), "ancestor", func(context.Context) (any, func(context.Context) error, error) {
		return "ancestor", func(context.Context) error {
			if cleanupCalls.Add(1) == 1 {
				return errors.Join(
					fmt.Errorf("nested dependency: %w", detachedResourcePoolCleanupError(dependencyErr)),
					errors.New("ancestor still owns retryable dependency cleanup"),
				)
			}
			return nil
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := lease.Release(context.Background()); err == nil || !errors.Is(err, dependencyErr) {
		t.Fatalf("ancestor Release error = %v, want nested dependency failure", err)
	}
	if stats := pool.Stats(); stats.Entries != 1 || stats.FailedCleanup != 1 {
		t.Fatalf("ancestor entry after nested detached marker = %+v, want retained retryable ancestor", stats)
	}
	if err := pool.RetryCleanup(context.Background(), "ancestor"); err != nil {
		t.Fatalf("retry ancestor cleanup: %v", err)
	}
	if got := cleanupCalls.Load(); got != 2 {
		t.Fatalf("ancestor cleanup calls = %d, want failed attempt plus retry", got)
	}
	if stats := pool.Stats(); stats.Entries != 0 || stats.FailedCleanup != 0 {
		t.Fatalf("pool after ancestor recovery = %+v, want empty pool", stats)
	}
}
