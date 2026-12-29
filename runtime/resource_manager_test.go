package runtime

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestResourceManagerSharesResourcesAcrossSessions(t *testing.T) {
	manager := NewResourceManager()
	first := newResourceTestSession(t, 801)
	second := newResourceTestSession(t, 802)
	var creates, cleanups atomic.Int32
	factory := func(context.Context) (any, func(context.Context) error, error) {
		creates.Add(1)
		return "shared", func(context.Context) error { cleanups.Add(1); return nil }, nil
	}
	lease1, value1, err := first.AcquireResource(context.Background(), manager, "connections", "primary", factory)
	if err != nil { t.Fatal(err) }
	lease2, value2, err := second.AcquireResource(context.Background(), manager, "connections", "primary", factory)
	if err != nil { t.Fatal(err) }
	if value1 != value2 || creates.Load() != 1 { t.Fatalf("values=%v/%v creates=%d", value1, value2, creates.Load()) }
	if err := first.Close(context.Background()); err != nil { t.Fatal(err) }
	if cleanups.Load() != 0 { t.Fatalf("cleanup before final session close = %d", cleanups.Load()) }
	if err := second.Close(context.Background()); err != nil { t.Fatal(err) }
	if cleanups.Load() != 1 { t.Fatalf("cleanup calls = %d, want 1", cleanups.Load()) }
	if err := lease1.Release(context.Background()); err != nil { t.Fatal(err) }
	if err := lease2.Release(context.Background()); err != nil { t.Fatal(err) }
}

// Manager shutdown must stop visiting pools when a pool cleanup cancels its context.
func TestResourceManagerCloseChecksCancellationAfterLockWait(t *testing.T) {
	manager := NewResourceManager()
	manager.closeGate = make(chan struct{}, 1)
	base, cancel := context.WithCancel(context.Background())
	defer cancel()
	ctx := &closeObservedContext{
		Context: base,
		atCheck: make(chan struct{}),
		proceed: make(chan struct{}),
	}
	done := make(chan error, 1)
	go func() { done <- manager.Close(ctx) }()
	select {
	case <-ctx.atCheck:
	case <-time.After(5 * time.Second):
		t.Fatal("Close did not reach the gate-level cancellation check")
	}

	// Pause after the gate-level check and cancel while Close contends on mu.
	manager.mu.Lock()
	close(ctx.proceed)
	cancel()
	manager.mu.Unlock()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Close error = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Close did not return after cancellation")
	}
	if stats := manager.Stats(); stats.Closed {
		t.Fatalf("manager became closed after canceled Close: %+v", stats)
	}
	for _, event := range manager.AuditEvents(0) {
		if event.Action == "manager-close" {
			t.Fatal("canceled Close recorded a manager-close event")
		}
	}
}

// A successful cleanup can cancel the manager shutdown after the pool has
// snapshotted multiple failed entries. The untouched entry must remain visible
// as pending cleanup and be drained by a later manager Close.
func TestResourceManagerClosePreservesEarlierPoolFailuresWhenCanceled(t *testing.T) {
	manager := NewResourceManager()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	firstFailure := errors.New("first pool cleanup failure")
	initialSecondFailure := errors.New("initial second pool cleanup failure")
	cancelFailure := errors.New("second pool cleanup failure during cancellation")
	var secondCalls atomic.Int32

	firstLease, _, err := manager.Acquire(context.Background(), "a-pool", "first", func(context.Context) (any, func(context.Context) error, error) {
		return "first", func(context.Context) error {
			return firstFailure
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	secondLease, _, err := manager.Acquire(context.Background(), "b-pool", "second", func(context.Context) (any, func(context.Context) error, error) {
		return "second", func(context.Context) error {
			if secondCalls.Add(1) == 1 {
				return initialSecondFailure
			}
			cancel()
			return cancelFailure
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := firstLease.Release(context.Background()); !errors.Is(err, firstFailure) {
		t.Fatalf("first lease release error = %v, want first cleanup failure", err)
	}
	if err := secondLease.Release(context.Background()); !errors.Is(err, initialSecondFailure) {
		t.Fatalf("second lease release error = %v, want initial second cleanup failure", err)
	}

	err = manager.Close(ctx)
	if err == nil {
		t.Fatal("manager Close error = nil, want aggregated cleanup failures")
	}
	firstPoolAt := strings.Index(err.Error(), `pool "a-pool"`)
	secondPoolAt := strings.Index(err.Error(), `pool "b-pool"`)
	if firstPoolAt < 0 || secondPoolAt < 0 || firstPoolAt >= secondPoolAt {
		t.Fatalf("manager Close error order = %q, want a-pool before b-pool", err)
	}
	if !errors.Is(err, firstFailure) {
		t.Errorf("manager Close error = %v, want earlier first-pool failure", err)
	}
	if !errors.Is(err, cancelFailure) {
		t.Errorf("manager Close error = %v, want second-pool cancellation failure", err)
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("manager Close error = %v, want context.Canceled", err)
	}
	if got := secondCalls.Load(); got != 2 {
		t.Fatalf("second pool cleanup calls = %d, want 2", got)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager invariants after canceled Close: %v", err)
	}
}

func TestResourceManagerCloseRetriesUntouchedFailedCleanupAfterCancellation(t *testing.T) {
	manager := NewResourceManager()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var firstCalls, pendingCalls atomic.Int32

	firstLease, _, err := manager.Acquire(context.Background(), "pool", "alpha", func(context.Context) (any, func(context.Context) error, error) {
		return "alpha", func(context.Context) error {
			switch firstCalls.Add(1) {
			case 1:
				return errors.New("initial alpha cleanup failure")
			case 2:
				cancel()
				return nil
			default:
				return nil
			}
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	pendingLease, _, err := manager.Acquire(context.Background(), "pool", "zeta", func(context.Context) (any, func(context.Context) error, error) {
		return "zeta", func(context.Context) error {
			if pendingCalls.Add(1) == 1 {
				return errors.New("initial zeta cleanup failure")
			}
			return nil
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := firstLease.Release(context.Background()); err == nil {
		t.Fatal("expected initial alpha cleanup failure")
	}
	if err := pendingLease.Release(context.Background()); err == nil {
		t.Fatal("expected initial zeta cleanup failure")
	}
	// Retain the pool handle before manager shutdown; Pool intentionally rejects
	// lookups after the manager has entered its closed state.
	pool, err := manager.Pool("pool")
	if err != nil {
		t.Fatal(err)
	}

	if err := manager.Close(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("manager Close error = %v, want context.Canceled", err)
	}
	statuses := pool.ResourceStatuses()
	if len(statuses) != 1 || statuses[0].Key != "zeta" || statuses[0].State != ResourcePoolEntryCleanupFailed ||
		!statuses[0].HasCleanup || statuses[0].Failure != "initial zeta cleanup failure" {
		t.Fatalf("pool statuses after canceled manager Close = %+v, want untouched zeta failure retained", statuses)
	}
	if err := pool.Validate(); err != nil {
		t.Fatalf("pool invariants after canceled manager Close: %v", err)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager invariants after canceled Close: %v", err)
	}
	if got := firstCalls.Load(); got != 2 {
		t.Fatalf("alpha cleanup calls = %d, want 2", got)
	}
	if got := pendingCalls.Load(); got != 1 {
		t.Fatalf("zeta cleanup calls = %d, want only initial failed attempt", got)
	}
	if stats := manager.Stats(); stats.Entries != 1 || stats.FailedCleanup != 1 {
		t.Fatalf("manager stats after canceled Close = %+v, want one untouched failed entry", stats)
	}

	if err := manager.Close(context.Background()); err != nil {
		t.Fatalf("manager Close retry: %v", err)
	}
	if got := pendingCalls.Load(); got != 2 {
		t.Fatalf("zeta cleanup calls after retry = %d, want 2", got)
	}
	if stats := manager.Stats(); stats.Entries != 0 || stats.FailedCleanup != 0 {
		t.Fatalf("manager stats after retry = %+v, want drained resources", stats)
	}
}

func TestResourceManagerCloseStopsAfterPoolCleanupCancellation(t *testing.T) {
	manager := NewResourceManager()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var firstCalls, laterCalls atomic.Int32

	firstLease, _, err := manager.Acquire(context.Background(), "a-pool", "first", func(context.Context) (any, func(context.Context) error, error) {
		return "first", func(context.Context) error {
			if firstCalls.Add(1) == 1 {
				return errors.New("initial failure")
			}
			cancel()
			return nil
		}, nil
	})
	if err != nil { t.Fatal(err) }
	laterLease, _, err := manager.Acquire(context.Background(), "b-pool", "later", func(context.Context) (any, func(context.Context) error, error) {
		return "later", func(context.Context) error {
			laterCalls.Add(1)
			return errors.New("retain later pool")
		}, nil
	})
	if err != nil { t.Fatal(err) }
	if err := firstLease.Release(context.Background()); err == nil { t.Fatal("expected first initial cleanup failure") }
	if err := laterLease.Release(context.Background()); err == nil { t.Fatal("expected later initial cleanup failure") }

	if err := manager.Close(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("manager Close error = %v, want context.Canceled", err)
	}
	if got := firstCalls.Load(); got != 2 {
		t.Fatalf("first cleanup calls = %d, want 2", got)
	}
	if got := laterCalls.Load(); got != 1 {
		t.Fatalf("later pool cleanup calls = %d, want only initial failed attempt", got)
	}
	stats := manager.Stats()
	if !stats.Closed || stats.Entries != 1 || stats.FailedCleanup != 1 {
		t.Fatalf("manager stats after canceled Close = %+v, want only later failed entry retained", stats)
	}
	if err := manager.Close(context.Background()); err == nil {
		t.Fatal("expected later pool cleanup failure on retry")
	}
	if got := laterCalls.Load(); got != 2 {
		t.Fatalf("later cleanup calls after retry = %d, want 2", got)
	}
}

// A pool can report both a cleanup failure and ErrResourcePoolBusy.
 // The manager must retain it for another pass when a later pool releases
 // the lease that made it busy.
func TestResourceManagerCloseRetriesPoolWithJoinedBusyAndCleanupFailure(t *testing.T) {
	manager := NewResourceManager()
	var failedCleanupCalls atomic.Int32
	var triggerCalls atomic.Int32
	failedLease, _, err := manager.Acquire(context.Background(), "a-pool", "failed", func(context.Context) (any, func(context.Context) error, error) {
		return "failed", func(context.Context) error {
			if failedCleanupCalls.Add(1) <= 2 {
				return errors.New("temporary cleanup failure")
			}
			return nil
		}, nil
	})
	if err != nil { t.Fatal(err) }
	if err := failedLease.Release(context.Background()); err == nil {
		t.Fatal("initial cleanup should fail")
	}

	activeLease, _, err := manager.Acquire(context.Background(), "a-pool", "active", func(context.Context) (any, func(context.Context) error, error) {
		return "active", func(context.Context) error { return nil }, nil
	})
	if err != nil { t.Fatal(err) }
	triggerLease, _, err := manager.Acquire(context.Background(), "b-pool", "release-trigger", func(context.Context) (any, func(context.Context) error, error) {
		return "trigger", func(context.Context) error {
			if triggerCalls.Add(1) == 1 {
				return errors.New("temporary trigger cleanup failure")
			}
			return activeLease.Release(context.Background())
		}, nil
	})
	if err != nil { t.Fatal(err) }
	if err := triggerLease.Release(context.Background()); err == nil {
		t.Fatal("initial trigger cleanup should fail")
	}

	if err := manager.Close(context.Background()); err != nil {
		t.Fatalf("manager Close should retry the partially busy pool: %v", err)
	}
	if got := failedCleanupCalls.Load(); got != 3 {
		t.Fatalf("failed resource cleanup calls = %d, want 3", got)
	}
	if stats := manager.Stats(); stats.Entries != 0 || stats.ActiveLeases != 0 || stats.FailedCleanup != 0 {
		t.Fatalf("manager stats after Close = %+v, want all resources drained", stats)
	}
}

func TestResourceManagerCloseDetectsCrossPoolLeaseReleaseWithCleanupFailure(t *testing.T) {
	manager := NewResourceManager()
	var failedCleanupCalls atomic.Int32
	failedLease, _, err := manager.Acquire(context.Background(), "a-pool", "failed", func(context.Context) (any, func(context.Context) error, error) {
		return "failed", func(context.Context) error {
			if failedCleanupCalls.Add(1) <= 2 {
				return errors.New("temporary cleanup failure")
			}
			return nil
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := failedLease.Release(context.Background()); err == nil {
		t.Fatal("initial cleanup should fail")
	}

	activeLease, _, err := manager.Acquire(context.Background(), "a-pool", "active", func(context.Context) (any, func(context.Context) error, error) {
		return "active", func(context.Context) error { return nil }, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	triggerErr := errors.New("trigger cleanup failure")
	var triggerCalls atomic.Int32
	triggerLease, _, err := manager.Acquire(context.Background(), "b-pool", "release-trigger", func(context.Context) (any, func(context.Context) error, error) {
		return "trigger", func(context.Context) error {
			switch triggerCalls.Add(1) {
			case 1:
				return errors.New("initial trigger cleanup failure")
			case 2:
				if err := activeLease.Release(context.Background()); err != nil {
					return err
				}
				return triggerErr
			default:
				return nil
			}
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := triggerLease.Release(context.Background()); err == nil {
		t.Fatal("initial trigger cleanup should fail")
	}

	closeErr := manager.Close(context.Background())
	if !errors.Is(closeErr, triggerErr) {
		t.Fatalf("manager Close error = %v, want trigger cleanup failure", closeErr)
	}
	if got := failedCleanupCalls.Load(); got != 3 {
		t.Fatalf("failed resource cleanup calls = %d, want 3 after cross-pool lease release", got)
	}
	if stats := manager.Stats(); stats.ActiveLeases != 0 || stats.Entries != 1 || stats.FailedCleanup != 1 {
		t.Fatalf("manager stats after first Close = %+v, want only trigger cleanup retained", stats)
	}
	if err := manager.Close(context.Background()); err != nil {
		t.Fatalf("manager Close retry: %v", err)
	}
	if stats := manager.Stats(); stats.Entries != 0 || stats.ActiveLeases != 0 || stats.FailedCleanup != 0 {
		t.Fatalf("manager stats after retry = %+v, want all resources drained", stats)
	}
}

func TestResourceManagerCloseRetriesBusyAndFailedPools(t *testing.T) {
	manager := NewResourceManager()
	lease, _, err := manager.Acquire(context.Background(), "files", "document", func(context.Context) (any, func(context.Context) error, error) {
		return "file", func(context.Context) error { return nil }, nil
	})
	if err != nil { t.Fatal(err) }
	if err := manager.Close(context.Background()); !errors.Is(err, ErrResourcePoolBusy) { t.Fatalf("Close error = %v", err) }
	if _, err := manager.Pool("late"); !errors.Is(err, ErrResourcePoolClosed) { t.Fatalf("Pool after close = %v", err) }
	if err := lease.Release(context.Background()); err != nil { t.Fatal(err) }
	if err := manager.Close(context.Background()); err != nil { t.Fatal(err) }
	if stats := manager.Stats(); !stats.Closed || stats.Pools != 1 || stats.Entries != 0 { t.Fatalf("stats = %+v", stats) }
}

func TestEvaluationSessionAcquireResourceRegistrationFailureRollsBack(t *testing.T) {
	session := newResourceTestSession(t, 803)
	if err := session.Close(context.Background()); err != nil { t.Fatal(err) }
	manager := NewResourceManager()
	var cleaned atomic.Int32
	_, _, err := session.AcquireResource(context.Background(), manager, "pool", "key", func(context.Context) (any, func(context.Context) error, error) {
		return "resource", func(context.Context) error { cleaned.Add(1); return nil }, nil
	})
	if !errors.Is(err, ErrEvaluationSessionClosed) { t.Fatalf("AcquireResource error = %v", err) }
	if cleaned.Load() != 1 { t.Fatalf("rollback cleanup calls = %d, want 1", cleaned.Load()) }
}

func TestResourceManagerStatsAggregate(t *testing.T) {
	manager := NewResourceManager()
	leaseA, _, err := manager.Acquire(context.Background(), "a", "one", func(context.Context) (any, func(context.Context) error, error) {
		return 1, func(context.Context) error { return nil }, nil
	})
	if err != nil { t.Fatal(err) }
	leaseB, _, err := manager.Acquire(context.Background(), "b", "two", func(context.Context) (any, func(context.Context) error, error) {
		return 2, func(context.Context) error { return nil }, nil
	})
	if err != nil { t.Fatal(err) }
	stats := manager.Stats()
	if stats.Pools != 2 || stats.Entries != 2 || stats.ActiveLeases != 2 { t.Fatalf("stats = %+v", stats) }
	_ = leaseA.Release(context.Background())
	_ = leaseB.Release(context.Background())
	if err := manager.Close(context.Background()); err != nil { t.Fatal(err) }
}

func TestResourceManagerCloseDuringRetryCleanupPreservesRecovery(t *testing.T) {
	manager := NewResourceManager()
	var cleanupCalls atomic.Int32
	cleanupEntered := make(chan struct{})
	finishCleanup := make(chan struct{})
	lease, _, err := manager.Acquire(context.Background(), "recovery", "resource", func(context.Context) (any, func(context.Context) error, error) {
		return "resource", func(context.Context) error {
			if cleanupCalls.Add(1) == 1 {
				return errors.New("initial cleanup failure")
			}
			close(cleanupEntered)
			<-finishCleanup
			return nil
		}, nil
	})
	if err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); err == nil {
		t.Fatal("expected initial cleanup failure")
	}

	retryDone := make(chan error, 1)
	go func() { retryDone <- manager.RetryCleanup(context.Background(), "recovery", "resource") }()
	select {
	case <-cleanupEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("manager RetryCleanup did not enter cleanup callback")
	}

	closeErr := manager.Close(context.Background())
	if !errors.Is(closeErr, ErrResourcePoolBusy) {
		t.Fatalf("Close during active retry = %v, want ErrResourcePoolBusy", closeErr)
	}
	if got := cleanupCalls.Load(); got != 2 {
		t.Fatalf("cleanup calls while retry is active = %d, want 2 total", got)
	}
	if stats := manager.Stats(); !stats.Closed || stats.Entries != 1 || stats.Releasing != 1 {
		t.Fatalf("manager state during retry/close handoff: %+v", stats)
	}

	close(finishCleanup)
	select {
	case err := <-retryDone:
		if err != nil { t.Fatalf("manager RetryCleanup: %v", err) }
	case <-time.After(5 * time.Second):
		t.Fatal("manager RetryCleanup did not finish")
	}
	if err := manager.Close(context.Background()); err != nil {
		t.Fatalf("Close after retry completion: %v", err)
	}
	if stats := manager.Stats(); stats.Entries != 0 || stats.FailedCleanup != 0 || stats.Releasing != 0 {
		t.Fatalf("manager state after recovery: %+v", stats)
	}
	if err := manager.Validate(); err != nil { t.Fatalf("Validate after recovery: %v", err) }

	var retryAudits, closeFailures, closeSuccesses int
	for _, event := range manager.AuditEvents(0) {
		switch event.Action {
		case "cleanup-retry":
			retryAudits++
		case "pool-close-failed":
			closeFailures++
		case "pool-close-finished":
			closeSuccesses++
		}
	}
	if retryAudits != 1 || closeFailures != 1 || closeSuccesses != 1 {
		t.Fatalf("recovery audit counts: retry=%d close-failed=%d close-finished=%d", retryAudits, closeFailures, closeSuccesses)
	}
}

func TestResourceManagerRetryCleanup(t *testing.T) {
	manager := NewResourceManager()
	var calls atomic.Int32
	lease, _, err := manager.Acquire(context.Background(), "temp", "resource", func(context.Context) (any, func(context.Context) error, error) {
		return "resource", func(context.Context) error {
			if calls.Add(1) == 1 { return errors.New("transient cleanup failure") }
			return nil
		}, nil
	})
	if err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); err == nil { t.Fatal("expected cleanup failure") }
	if err := manager.RetryCleanup(context.Background(), "temp", "resource"); err != nil { t.Fatal(err) }
	if stats := manager.Stats(); stats.FailedCleanup != 0 || stats.Entries != 0 { t.Fatalf("stats after recovery = %+v", stats) }
	if err := manager.Close(context.Background()); err != nil { t.Fatal(err) }
}

func TestEvaluationSessionCloseContextReachesPooledResourceCleanup(t *testing.T) {
	session := newResourceTestSession(t, 804)
	manager := NewResourceManager()
	entered := make(chan struct{})
	var calls atomic.Int32
	_, _, err := session.AcquireResource(context.Background(), manager, "network", "socket", func(context.Context) (any, func(context.Context) error, error) {
		return "socket", func(ctx context.Context) error {
			if calls.Add(1) == 1 {
				close(entered)
				<-ctx.Done()
				return ctx.Err()
			}
			return nil
		}, nil
	})
	if err != nil { t.Fatal(err) }
	ctx, cancel := context.WithCancel(context.Background())
	closeDone := make(chan error, 1)
	go func() { closeDone <- session.Close(ctx) }()
	<-entered
	cancel()
	if err := <-closeDone; !errors.Is(err, context.Canceled) { t.Fatalf("session Close error = %v, want context.Canceled", err) }
	if stats := manager.Stats(); stats.FailedCleanup != 1 { t.Fatalf("manager stats after canceled cleanup = %+v", stats) }
	if err := manager.RetryCleanup(context.Background(), "network", "socket"); err != nil { t.Fatal(err) }
	if stats := manager.Stats(); stats.Entries != 0 || stats.FailedCleanup != 0 { t.Fatalf("manager stats after retry = %+v", stats) }
}

func TestResourceManagerLeakDiagnosticsIncludePoolAndSessionOwner(t *testing.T) {
	manager := NewResourceManager()
	session := newResourceTestSession(t, 805)
	lease, _, err := session.AcquireResource(context.Background(), manager, "sockets", "primary", func(context.Context) (any, func(context.Context) error, error) {
		return "socket", func(context.Context) error { return nil }, nil
	})
	if err != nil { t.Fatal(err) }
	leaks := manager.Leaks(0)
	if len(leaks) != 1 { t.Fatalf("leaks = %d, want 1", len(leaks)) }
	if leaks[0].Pool != "sockets" || leaks[0].Key != "primary" || leaks[0].References != 1 {
		t.Fatalf("unexpected manager leak: %+v", leaks[0])
	}
	if len(leaks[0].Leases) != 1 || !strings.HasPrefix(leaks[0].Leases[0].Owner, "evaluation-session@") {
		t.Fatalf("unexpected lease owner: %+v", leaks[0].Leases)
	}
	if err := session.Close(context.Background()); err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); err != nil { t.Fatal(err) }
	if got := manager.Leaks(0); len(got) != 0 { t.Fatalf("leaks after close = %d, want 0", len(got)) }
}


func TestResourceManagerAcquireWithDependenciesReleasesInReverseOrder(t *testing.T) {
	manager := NewResourceManager()
	var mu sync.Mutex
	var order []string
	record := func(name string) func(context.Context) error {
		return func(context.Context) error { mu.Lock(); order = append(order, name); mu.Unlock(); return nil }
	}
	lease, value, err := manager.AcquireWithDependencies(context.Background(), "app", "server", "test-owner", []ResourceDependency{
		{PoolName: "infra", Key: "network", Owner: "network-owner", Factory: func(context.Context) (any, func(context.Context) error, error) {
			return "network", record("network"), nil
		}},
		{PoolName: "infra", Key: "database", Owner: "db-owner", Factory: func(context.Context) (any, func(context.Context) error, error) {
			return "database", record("database"), nil
		}},
	}, func(context.Context) (any, func(context.Context) error, error) {
		return "server", record("server"), nil
	})
	if err != nil { t.Fatal(err) }
	if value != "server" || lease == nil { t.Fatalf("unexpected primary resource: %v", value) }
	if stats := manager.Stats(); stats.ActiveLeases != 3 || stats.DependencyEdges != 2 {
		t.Fatalf("manager stats = %+v; want 3 leases and 2 dependency edges", stats)
	}
	if err := lease.Release(context.Background()); err != nil { t.Fatal(err) }
	want := []string{"server", "database", "network"}
	if !reflect.DeepEqual(order, want) { t.Fatalf("cleanup order = %v; want %v", order, want) }
	if stats := manager.Stats(); stats.ActiveLeases != 0 || stats.Entries != 0 { t.Fatalf("stats after release = %+v", stats) }
}

func TestResourceManagerDependencyCycleRejected(t *testing.T) {
	manager := NewResourceManager()
	factory := func(context.Context) (any, func(context.Context) error, error) {
		return "value", func(context.Context) error { return nil }, nil
	}
	lease, _, err := manager.AcquireWithDependencies(context.Background(), "pool", "A", "", []ResourceDependency{
		{PoolName: "pool", Key: "B", Factory: factory},
	}, factory)
	if err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); err != nil { t.Fatal(err) }
	_, _, err = manager.AcquireWithDependencies(context.Background(), "pool", "B", "", []ResourceDependency{
		{PoolName: "pool", Key: "A", Factory: factory},
	}, factory)
	if err == nil || !strings.Contains(err.Error(), "cycle") { t.Fatalf("cycle error = %v; want cycle rejection", err) }
	if stats := manager.Stats(); stats.ActiveLeases != 0 { t.Fatalf("cycle rejection leaked leases: %+v", stats) }
}

func TestResourceManagerDependencyCleanupCancellationCanBeRetried(t *testing.T) {
	manager := NewResourceManager()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var dependencyCalls, primaryCalls atomic.Int32
	lease, _, err := manager.AcquireWithDependencies(context.Background(), "app", "primary", "owner", []ResourceDependency{
		{PoolName: "infra", Key: "dependency", Factory: func(context.Context) (any, func(context.Context) error, error) {
			return "dependency", func(context.Context) error {
				dependencyCalls.Add(1)
				cancel()
				return nil
			}, nil
		}},
	}, func(context.Context) (any, func(context.Context) error, error) {
		return "primary", func(context.Context) error {
			primaryCalls.Add(1)
			return nil
		}, nil
	})
	if err != nil { t.Fatal(err) }
	if err := lease.Release(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("primary Release error = %v, want context.Canceled", err)
	}
	if stats := manager.Stats(); stats.Entries != 1 || stats.FailedCleanup != 1 {
		t.Fatalf("stats after canceled dependency cleanup = %+v, want only retryable primary retained", stats)
	}
	if err := manager.RetryCleanup(context.Background(), "app", "primary"); err != nil {
		t.Fatalf("retry primary cleanup after dependency already completed: %v", err)
	}
	if got := dependencyCalls.Load(); got != 1 {
		t.Fatalf("dependency cleanup calls = %d, want 1", got)
	}
	if got := primaryCalls.Load(); got != 1 {
		t.Fatalf("primary cleanup calls = %d, want 1", got)
	}
	if stats := manager.Stats(); stats.Entries != 0 || stats.ActiveLeases != 0 || stats.FailedCleanup != 0 {
		t.Fatalf("stats after recovery = %+v, want all resources drained", stats)
	}
}

func TestResourceManagerDependencyGraphReservationSurvivesConcurrentFailure(t *testing.T) {
	manager := NewResourceManager()
	// This test drives reservation helpers directly rather than going through
	// AcquireWithDependencies, so register the graph's named pools explicitly.
	for _, name := range []string{"app", "infra"} {
		if _, err := manager.Pool(name); err != nil {
			t.Fatalf("create %s pool: %v", name, err)
		}
	}
	primary := resourceNode{pool: "app", key: "service"}
	deps := []ResourceDependency{{PoolName: "infra", Key: "database", Factory: func(context.Context) (any, func(context.Context) error, error) {
		return "database", func(context.Context) error { return nil }, nil
	}}}
	if err := manager.reserveDependencyEdges(primary, deps); err != nil {
		t.Fatal(err)
	}
	if err := manager.reserveDependencyEdges(primary, deps); err != nil {
		t.Fatal(err)
	}
	manager.rollbackDependencyReservation(primary)
	if graph := manager.DependencyGraph(); len(graph.Edges) != 1 {
		t.Fatalf("graph after one concurrent reservation rolls back = %+v, want edge retained", graph)
	}
	manager.commitDependencyReservation(primary)
	if graph := manager.DependencyGraph(); len(graph.Edges) != 1 {
		t.Fatalf("graph after remaining reservation commits = %+v, want edge retained", graph)
	}

	failedPrimary := resourceNode{pool: "app", key: "failed"}
	if err := manager.reserveDependencyEdges(failedPrimary, deps); err != nil {
		t.Fatal(err)
	}
	manager.rollbackDependencyReservation(failedPrimary)
	if graph := manager.DependencyGraph(); len(graph.Edges) != 1 {
		t.Fatalf("graph after all reservations fail = %+v, want only committed edge", graph)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after reservation lifecycle: %v", err)
	}
}

func TestResourceManagerPrimaryRollbackFailureRetainsDependencyGraph(t *testing.T) {
	manager := NewResourceManager()
	var primaryCleanupCalls, dependencyCleanupCalls atomic.Int32
	_, _, err := manager.AcquireWithDependencies(context.Background(), "z-app", "service", "owner", []ResourceDependency{
		{PoolName: "a-infra", Key: "database", Factory: func(context.Context) (any, func(context.Context) error, error) {
			return "database", func(context.Context) error {
				dependencyCleanupCalls.Add(1)
				return nil
			}, nil
		}},
	}, func(context.Context) (any, func(context.Context) error, error) {
		return "service", func(context.Context) error {
			if primaryCleanupCalls.Add(1) == 1 {
				return errors.New("primary rollback cleanup failed")
			}
			return nil
		}, errors.New("primary factory failed")
	})
	if err == nil {
		t.Fatal("expected primary factory failure")
	}
	if got := primaryCleanupCalls.Load(); got != 1 {
		t.Fatalf("primary rollback cleanup calls = %d, want 1", got)
	}
	if got := dependencyCleanupCalls.Load(); got != 0 {
		t.Fatalf("dependency cleanup ran while retained primary still owns its lease: %d", got)
	}
	graph := manager.DependencyGraph()
	if len(graph.Edges) != 1 || graph.Edges[0].From.Pool != "z-app" || graph.Edges[0].To.Pool != "a-infra" {
		t.Fatalf("dependency graph lost retained primary relationship: %+v", graph)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation with retained primary rollback: %v", err)
	}

	if err := manager.Close(context.Background()); err != nil {
		t.Fatalf("manager close should retry retained primary cleanup and release dependency: %v", err)
	}
	if got := primaryCleanupCalls.Load(); got != 2 {
		t.Fatalf("primary cleanup calls after close = %d, want 2", got)
	}
	if got := dependencyCleanupCalls.Load(); got != 1 {
		t.Fatalf("dependency cleanup calls after close = %d, want 1", got)
	}
	var closeOrder []string
	for _, event := range manager.AuditEvents(0) {
		if event.Action == "pool-close-start" {
			closeOrder = append(closeOrder, event.Pool)
		}
	}
	if len(closeOrder) < 2 || closeOrder[0] != "z-app" || closeOrder[1] != "a-infra" {
		t.Fatalf("pool close order = %v, want retained primary pool before dependency pool", closeOrder)
	}
	if stats := manager.Stats(); stats.Entries != 0 || stats.ActiveLeases != 0 || stats.FailedCleanup != 0 {
		t.Fatalf("resources remain after recovery: %+v", stats)
	}
}

func TestResourceManagerFailedDependencyAcquisitionDoesNotRetainGraphDeclaration(t *testing.T) {
	manager := NewResourceManager()
	cleanupCalls := atomic.Int32{}
	cleanupFactory := func(context.Context) (any, func(context.Context) error, error) {
		return "dependency", func(context.Context) error {
			cleanupCalls.Add(1)
			return nil
		}, nil
	}
	primaryFactory := func(context.Context) (any, func(context.Context) error, error) {
		return "primary", func(context.Context) error { return nil }, nil
	}
	_, _, err := manager.AcquireWithDependencies(context.Background(), "app", "service", "owner", []ResourceDependency{
		{PoolName: "infra", Key: "temporary", Factory: cleanupFactory},
		{PoolName: "infra", Key: "unavailable", Factory: func(context.Context) (any, func(context.Context) error, error) {
			return nil, nil, errors.New("dependency unavailable")
		}},
	}, primaryFactory)
	if err == nil {
		t.Fatal("expected dependency acquisition failure")
	}
	if got := cleanupCalls.Load(); got != 1 {
		t.Fatalf("rolled-back dependency cleanup calls = %d, want 1", got)
	}
	if graph := manager.DependencyGraph(); len(graph.Nodes) != 0 || len(graph.Edges) != 0 {
		t.Fatalf("failed dependency acquisition retained graph declaration: %+v", graph)
	}

	lease, _, err := manager.AcquireWithDependencies(context.Background(), "app", "service", "owner", []ResourceDependency{
		{PoolName: "infra", Key: "healthy", Factory: cleanupFactory},
	}, primaryFactory)
	if err != nil {
		t.Fatalf("retry with a different dependency set: %v", err)
	}
	graph := manager.DependencyGraph()
	if len(graph.Edges) != 1 || graph.Edges[0].To.Key != "healthy" {
		t.Fatalf("successful retry graph = %+v, want only healthy dependency", graph)
	}
	if err := lease.Release(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after retry: %v", err)
	}
}

func TestResourceManagerPrimaryFactoryFailureDoesNotRetainGraphDeclaration(t *testing.T) {
	manager := NewResourceManager()
	var dependencyCleanupCalls atomic.Int32
	dependencyFactory := func(context.Context) (any, func(context.Context) error, error) {
		return "dependency", func(context.Context) error {
			dependencyCleanupCalls.Add(1)
			return nil
		}, nil
	}
	_, _, err := manager.AcquireWithDependencies(context.Background(), "app", "service", "owner", []ResourceDependency{
		{PoolName: "infra", Key: "temporary", Factory: dependencyFactory},
	}, func(context.Context) (any, func(context.Context) error, error) {
		return nil, nil, errors.New("primary unavailable")
	})
	if err == nil {
		t.Fatal("expected primary factory failure")
	}
	if got := dependencyCleanupCalls.Load(); got != 1 {
		t.Fatalf("dependency cleanup calls after primary failure = %d, want 1", got)
	}
	if graph := manager.DependencyGraph(); len(graph.Nodes) != 0 || len(graph.Edges) != 0 {
		t.Fatalf("failed primary acquisition retained graph declaration: %+v", graph)
	}

	lease, _, err := manager.AcquireWithDependencies(context.Background(), "app", "service", "owner", []ResourceDependency{
		{PoolName: "infra", Key: "replacement", Factory: dependencyFactory},
	}, func(context.Context) (any, func(context.Context) error, error) {
		return "primary", func(context.Context) error { return nil }, nil
	})
	if err != nil {
		t.Fatalf("retry after primary factory failure: %v", err)
	}
	graph := manager.DependencyGraph()
	if len(graph.Edges) != 1 || graph.Edges[0].To.Key != "replacement" {
		t.Fatalf("successful retry graph = %+v, want replacement dependency", graph)
	}
	if err := lease.Release(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after retry: %v", err)
	}
}


func TestResourceManagerPrimaryFactoryPanicDoesNotRetainDependencyGraph(t *testing.T) {
	manager := NewResourceManager()
	var dependencyCleanupCalls atomic.Int32
	dependencyFactory := func(context.Context) (any, func(context.Context) error, error) {
		return "dependency", func(context.Context) error {
			dependencyCleanupCalls.Add(1)
			return nil
		}, nil
	}

	_, _, err := manager.AcquireWithDependencies(context.Background(), "app", "service", "owner", []ResourceDependency{
		{PoolName: "infra", Key: "temporary", Factory: dependencyFactory},
	}, func(context.Context) (any, func(context.Context) error, error) {
		panic("primary factory exploded")
	})
	if err == nil || !strings.Contains(err.Error(), "resource factory panic: primary factory exploded") {
		t.Fatalf("primary acquisition error = %v, want recovered factory panic", err)
	}
	if got := dependencyCleanupCalls.Load(); got != 1 {
		t.Fatalf("dependency cleanup calls after primary factory panic = %d, want 1", got)
	}
	if graph := manager.DependencyGraph(); len(graph.Nodes) != 0 || len(graph.Edges) != 0 {
		t.Fatalf("panicked primary acquisition retained dependency graph: %+v", graph)
	}
	if stats := manager.Stats(); stats.Entries != 0 || stats.ActiveLeases != 0 {
		t.Fatalf("manager stats after primary factory panic = %+v, want no retained resources", stats)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after primary factory panic: %v", err)
	}

	lease, _, err := manager.AcquireWithDependencies(context.Background(), "app", "service", "owner", []ResourceDependency{
		{PoolName: "infra", Key: "replacement", Factory: dependencyFactory},
	}, func(context.Context) (any, func(context.Context) error, error) {
		return "primary", func(context.Context) error { return nil }, nil
	})
	if err != nil {
		t.Fatalf("retry after primary factory panic: %v", err)
	}
	graph := manager.DependencyGraph()
	if len(graph.Edges) != 1 || graph.Edges[0].To.Key != "replacement" {
		t.Fatalf("successful retry graph = %+v, want replacement dependency", graph)
	}
	if err := lease.Release(context.Background()); err != nil {
		t.Fatalf("release retried primary: %v", err)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after successful retry: %v", err)
	}
}

func TestResourceManagerDependencyFactoryPanicRollsBackEarlierDependencies(t *testing.T) {
	manager := NewResourceManager()
	var cleanupCalls atomic.Int32
	_, _, err := manager.AcquireWithDependencies(context.Background(), "app", "service", "owner", []ResourceDependency{
		{PoolName: "infra", Key: "first", Factory: func(context.Context) (any, func(context.Context) error, error) {
			return "first", func(context.Context) error {
				cleanupCalls.Add(1)
				return nil
			}, nil
		}},
		{PoolName: "infra", Key: "second", Factory: func(context.Context) (any, func(context.Context) error, error) {
			panic("dependency factory exploded")
		}},
	}, func(context.Context) (any, func(context.Context) error, error) {
		t.Fatal("primary factory must not run after dependency factory panic")
		return nil, nil, nil
	})
	if err == nil || !strings.Contains(err.Error(), "resource factory panic: dependency factory exploded") {
		t.Fatalf("dependency acquisition error = %v, want recovered dependency factory panic", err)
	}
	if got := cleanupCalls.Load(); got != 1 {
		t.Fatalf("earlier dependency cleanup calls = %d, want exactly 1", got)
	}
	if stats := manager.Stats(); stats.Entries != 0 || stats.ActiveLeases != 0 || stats.FailedCleanup != 0 {
		t.Fatalf("manager stats after dependency factory panic = %+v, want no retained resources", stats)
	}
	if graph := manager.DependencyGraph(); len(graph.Nodes) != 0 || len(graph.Edges) != 0 {
		t.Fatalf("dependency graph after dependency factory panic = %+v, want empty graph", graph)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after dependency factory panic: %v", err)
	}

	lease, _, err := manager.AcquireWithDependencies(context.Background(), "app", "service", "owner", []ResourceDependency{
		{PoolName: "infra", Key: "replacement", Factory: func(context.Context) (any, func(context.Context) error, error) {
			return "replacement", func(context.Context) error { return nil }, nil
		}},
	}, func(context.Context) (any, func(context.Context) error, error) {
		return "primary", func(context.Context) error { return nil }, nil
	})
	if err != nil {
		t.Fatalf("retry after dependency factory panic: %v", err)
	}
	if err := lease.Release(context.Background()); err != nil {
		t.Fatalf("release retried primary: %v", err)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after successful retry: %v", err)
	}
}

func TestResourceManagerDependencyAcquisitionFailureRollsBackEarlierDependencies(t *testing.T) {
	manager := NewResourceManager()
	var cleanup atomic.Int32
	_, _, err := manager.AcquireWithDependencies(context.Background(), "app", "main", "", []ResourceDependency{
		{PoolName: "infra", Key: "first", Factory: func(context.Context) (any, func(context.Context) error, error) {
			return "first", func(context.Context) error { cleanup.Add(1); return nil }, nil
		}},
		{PoolName: "infra", Key: "second", Factory: func(context.Context) (any, func(context.Context) error, error) {
			return nil, nil, errors.New("dependency unavailable")
		}},
	}, func(context.Context) (any, func(context.Context) error, error) {
		t.Fatal("primary factory must not run")
		return nil, nil, nil
	})
	if err == nil { t.Fatal("expected dependency acquisition failure") }
	if cleanup.Load() != 1 { t.Fatalf("dependency cleanup calls = %d; want 1", cleanup.Load()) }
	if stats := manager.Stats(); stats.ActiveLeases != 0 || stats.Entries != 0 { t.Fatalf("rollback stats = %+v", stats) }
}


func TestResourceManagerSharedDependencyCleanupRetryDoesNotRepeatPrimaryCleanup(t *testing.T) {
	manager := NewResourceManager()
	var dependencyFactoryCalls, dependencyCleanupCalls atomic.Int32
	var firstPrimaryCleanupCalls, secondPrimaryCleanupCalls atomic.Int32
	dependency := ResourceDependency{
		PoolName: "infra",
		Key: "shared",
		Owner: "shared-owner",
		Factory: func(context.Context) (any, func(context.Context) error, error) {
			dependencyFactoryCalls.Add(1)
			return "shared", func(context.Context) error {
				if dependencyCleanupCalls.Add(1) <= 2 {
					return errors.New("shared dependency cleanup temporarily unavailable")
				}
				return nil
			}, nil
		},
	}
	first, _, err := manager.AcquireWithDependencies(context.Background(), "apps", "first", "first-owner", []ResourceDependency{dependency},
		func(context.Context) (any, func(context.Context) error, error) {
			return "first", func(context.Context) error { firstPrimaryCleanupCalls.Add(1); return nil }, nil
		})
	if err != nil {
		t.Fatalf("acquire first primary: %v", err)
	}
	second, _, err := manager.AcquireWithDependencies(context.Background(), "apps", "second", "second-owner", []ResourceDependency{dependency},
		func(context.Context) (any, func(context.Context) error, error) {
			return "second", func(context.Context) error { secondPrimaryCleanupCalls.Add(1); return nil }, nil
		})
	if err != nil {
		t.Fatalf("acquire second primary: %v", err)
	}
	if err := first.Release(context.Background()); err != nil {
		t.Fatalf("release first primary while shared dependency remains leased: %v", err)
	}
	if firstPrimaryCleanupCalls.Load() != 1 || secondPrimaryCleanupCalls.Load() != 0 || dependencyCleanupCalls.Load() != 0 {
		t.Fatalf("cleanup calls after first release: first=%d second=%d dependency=%d, want 1/0/0",
			firstPrimaryCleanupCalls.Load(), secondPrimaryCleanupCalls.Load(), dependencyCleanupCalls.Load())
	}

	err = second.Release(context.Background())
	if err == nil || !strings.Contains(err.Error(), "shared dependency cleanup temporarily unavailable") {
		t.Fatalf("last primary release error = %v, want shared dependency cleanup failure", err)
	}
	if firstPrimaryCleanupCalls.Load() != 1 || secondPrimaryCleanupCalls.Load() != 1 || dependencyCleanupCalls.Load() != 2 {
		t.Fatalf("cleanup calls after failed final release: first=%d second=%d dependency=%d, want 1/1/2",
			firstPrimaryCleanupCalls.Load(), secondPrimaryCleanupCalls.Load(), dependencyCleanupCalls.Load())
	}
	if stats := manager.Stats(); stats.Entries != 1 || stats.ActiveLeases != 0 || stats.FailedCleanup != 1 {
		t.Fatalf("manager stats after shared dependency cleanup failure = %+v, want one failed shared dependency entry", stats)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after shared dependency cleanup failure: %v", err)
	}

	if err := manager.RetryCleanup(context.Background(), "apps", "second"); err != nil {
		t.Fatalf("retry final primary cleanup: %v", err)
	}
	if firstPrimaryCleanupCalls.Load() != 1 || secondPrimaryCleanupCalls.Load() != 1 || dependencyCleanupCalls.Load() != 3 {
		t.Fatalf("cleanup calls after shared dependency recovery: first=%d second=%d dependency=%d, want 1/1/3",
			firstPrimaryCleanupCalls.Load(), secondPrimaryCleanupCalls.Load(), dependencyCleanupCalls.Load())
	}
	if stats := manager.Stats(); stats.Entries != 0 || stats.ActiveLeases != 0 || stats.FailedCleanup != 0 {
		t.Fatalf("manager stats after shared dependency recovery = %+v, want fully drained manager", stats)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after shared dependency recovery: %v", err)
	}
}


func TestResourceManagerConcurrentSharedParentReleasesCleanupDependencyOnce(t *testing.T) {
	manager := NewResourceManager()
	var dependencyFactoryCalls, dependencyCleanupCalls atomic.Int32
	var firstPrimaryCleanupCalls, secondPrimaryCleanupCalls atomic.Int32
	dependencyEntered := make(chan struct{})
	allowDependencyCleanup := make(chan struct{})
	dependency := ResourceDependency{
		PoolName: "infra",
		Key: "shared",
		Factory: func(context.Context) (any, func(context.Context) error, error) {
			dependencyFactoryCalls.Add(1)
			return "shared", func(context.Context) error {
				if dependencyCleanupCalls.Add(1) == 1 {
					close(dependencyEntered)
					<-allowDependencyCleanup
				}
				return nil
			}, nil
		},
	}
	first, _, err := manager.AcquireWithDependencies(context.Background(), "apps", "first", "first-owner", []ResourceDependency{dependency},
		func(context.Context) (any, func(context.Context) error, error) {
			return "first", func(context.Context) error { firstPrimaryCleanupCalls.Add(1); return nil }, nil
		})
	if err != nil {
		t.Fatalf("acquire first primary: %v", err)
	}
	second, _, err := manager.AcquireWithDependencies(context.Background(), "apps", "second", "second-owner", []ResourceDependency{dependency},
		func(context.Context) (any, func(context.Context) error, error) {
			return "second", func(context.Context) error { secondPrimaryCleanupCalls.Add(1); return nil }, nil
		})
	if err != nil {
		t.Fatalf("acquire second primary: %v", err)
	}
	if got := dependencyFactoryCalls.Load(); got != 1 {
		t.Fatalf("dependency factory calls = %d, want 1", got)
	}

	start := make(chan struct{})
	results := make(chan error, 2)
	go func() { <-start; results <- first.Release(context.Background()) }()
	go func() { <-start; results <- second.Release(context.Background()) }()
	close(start)

	select {
	case <-dependencyEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("shared dependency cleanup did not start")
	}
	if got := dependencyCleanupCalls.Load(); got != 1 {
		t.Fatalf("overlapping shared dependency cleanup calls = %d, want exactly 1", got)
	}
	close(allowDependencyCleanup)

	for i := 0; i < 2; i++ {
		select {
		case err := <-results:
			if err != nil {
				t.Fatalf("concurrent parent release %d: %v", i+1, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("concurrent parent release did not finish")
		}
	}
	if got := firstPrimaryCleanupCalls.Load(); got != 1 {
		t.Fatalf("first primary cleanup calls = %d, want 1", got)
	}
	if got := secondPrimaryCleanupCalls.Load(); got != 1 {
		t.Fatalf("second primary cleanup calls = %d, want 1", got)
	}
	if got := dependencyCleanupCalls.Load(); got != 1 {
		t.Fatalf("shared dependency cleanup calls = %d, want 1", got)
	}
	if stats := manager.Stats(); stats.Entries != 0 || stats.ActiveLeases != 0 || stats.FailedCleanup != 0 || stats.Releasing != 0 {
		t.Fatalf("manager stats after concurrent shared releases = %+v, want fully drained manager", stats)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after concurrent shared releases: %v", err)
	}
}


func TestResourceManagerConcurrentSharedParentReleaseFailureRetainsDependencyOwnership(t *testing.T) {
	manager := NewResourceManager()
	var dependencyFactoryCalls, dependencyCleanupCalls atomic.Int32
	var failingPrimaryCleanupCalls, successfulPrimaryCleanupCalls atomic.Int32
	dependency := ResourceDependency{
		PoolName: "infra",
		Key: "shared",
		Factory: func(context.Context) (any, func(context.Context) error, error) {
			dependencyFactoryCalls.Add(1)
			return "shared", func(context.Context) error {
				dependencyCleanupCalls.Add(1)
				return nil
			}, nil
		},
	}
	failing, _, err := manager.AcquireWithDependencies(context.Background(), "apps", "failing", "failing-owner", []ResourceDependency{dependency},
		func(context.Context) (any, func(context.Context) error, error) {
			return "failing", func(context.Context) error {
				if failingPrimaryCleanupCalls.Add(1) == 1 {
					return errors.New("primary cleanup temporarily unavailable")
				}
				return nil
			}, nil
		})
	if err != nil {
		t.Fatalf("acquire failing primary: %v", err)
	}
	successful, _, err := manager.AcquireWithDependencies(context.Background(), "apps", "successful", "successful-owner", []ResourceDependency{dependency},
		func(context.Context) (any, func(context.Context) error, error) {
			return "successful", func(context.Context) error {
				successfulPrimaryCleanupCalls.Add(1)
				return nil
			}, nil
		})
	if err != nil {
		t.Fatalf("acquire successful primary: %v", err)
	}
	if got := dependencyFactoryCalls.Load(); got != 1 {
		t.Fatalf("shared dependency factory calls = %d, want 1", got)
	}

	start := make(chan struct{})
	type releaseResult struct {
		name string
		err error
	}
	results := make(chan releaseResult, 2)
	go func() { <-start; results <- releaseResult{name: "failing", err: failing.Release(context.Background())} }()
	go func() { <-start; results <- releaseResult{name: "successful", err: successful.Release(context.Background())} }()
	close(start)

	var failingErr error
	for i := 0; i < 2; i++ {
		select {
		case result := <-results:
			if result.name == "failing" {
				failingErr = result.err
			} else if result.err != nil {
				t.Fatalf("successful parent release: %v", result.err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("concurrent parent releases did not finish")
		}
	}
	if failingErr == nil || !strings.Contains(failingErr.Error(), "primary cleanup temporarily unavailable") {
		t.Fatalf("failing parent release error = %v, want primary cleanup failure", failingErr)
	}
	if got := failingPrimaryCleanupCalls.Load(); got != 1 {
		t.Fatalf("failing primary cleanup calls before retry = %d, want 1", got)
	}
	if got := successfulPrimaryCleanupCalls.Load(); got != 1 {
		t.Fatalf("successful primary cleanup calls = %d, want 1", got)
	}
	if got := dependencyCleanupCalls.Load(); got != 0 {
		t.Fatalf("shared dependency cleanup before failed parent recovery = %d, want 0 while ownership is retained", got)
	}
	if stats := manager.Stats(); stats.Entries != 2 || stats.FailedCleanup != 1 {
		t.Fatalf("manager stats after concurrent partial release = %+v, want failed parent and retained dependency", stats)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after concurrent partial release: %v", err)
	}

	if err := manager.RetryCleanup(context.Background(), "apps", "failing"); err != nil {
		t.Fatalf("retry failing parent cleanup: %v", err)
	}
	if got := failingPrimaryCleanupCalls.Load(); got != 2 {
		t.Fatalf("failing primary cleanup calls after retry = %d, want 2", got)
	}
	if got := successfulPrimaryCleanupCalls.Load(); got != 1 {
		t.Fatalf("successful primary cleanup repeated during recovery = %d, want 1", got)
	}
	if got := dependencyCleanupCalls.Load(); got != 1 {
		t.Fatalf("shared dependency cleanup after final parent recovery = %d, want 1", got)
	}
	if stats := manager.Stats(); stats.Entries != 0 || stats.ActiveLeases != 0 || stats.FailedCleanup != 0 || stats.Releasing != 0 {
		t.Fatalf("manager stats after parent recovery = %+v, want fully drained manager", stats)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after parent recovery: %v", err)
	}
}


func TestResourceManagerCloseRetriesFailedSharedParentWithoutRepeatingSiblingCleanup(t *testing.T) {
	manager := NewResourceManager()
	var dependencyFactoryCalls, dependencyCleanupCalls atomic.Int32
	var failingPrimaryCleanupCalls, successfulPrimaryCleanupCalls atomic.Int32
	dependency := ResourceDependency{
		PoolName: "infra",
		Key: "shared",
		Factory: func(context.Context) (any, func(context.Context) error, error) {
			dependencyFactoryCalls.Add(1)
			return "shared", func(context.Context) error {
				dependencyCleanupCalls.Add(1)
				return nil
			}, nil
		},
	}
	failingLease, _, err := manager.AcquireWithDependencies(context.Background(), "apps", "failing", "failing-owner", []ResourceDependency{dependency},
		func(context.Context) (any, func(context.Context) error, error) {
			return "failing", func(context.Context) error {
				if failingPrimaryCleanupCalls.Add(1) <= 2 {
					return errors.New("primary cleanup temporarily unavailable")
				}
				return nil
			}, nil
		})
	if err != nil {
		t.Fatalf("acquire failing primary: %v", err)
	}
	successfulLease, _, err := manager.AcquireWithDependencies(context.Background(), "apps", "successful", "successful-owner", []ResourceDependency{dependency},
		func(context.Context) (any, func(context.Context) error, error) {
			return "successful", func(context.Context) error {
				successfulPrimaryCleanupCalls.Add(1)
				return nil
			}, nil
		})
	if err != nil {
		t.Fatalf("acquire successful primary: %v", err)
	}

	// Close reports active leases as Busy; release the caller-owned leases so
	// this test exercises retryable cleanup failures rather than leaked leases.
	if err := failingLease.Release(context.Background()); err == nil || !strings.Contains(err.Error(), "primary cleanup temporarily unavailable") {
		t.Fatalf("initial failing-parent release = %v, want primary cleanup failure", err)
	}
	if err := successfulLease.Release(context.Background()); err != nil {
		t.Fatalf("release successful sibling before Close: %v", err)
	}
	if got := failingPrimaryCleanupCalls.Load(); got != 1 {
		t.Fatalf("failing primary cleanup calls before Close = %d, want 1", got)
	}

	firstCloseErr := manager.Close(context.Background())
	if firstCloseErr == nil || !strings.Contains(firstCloseErr.Error(), "primary cleanup temporarily unavailable") {
		t.Fatalf("first Close error = %v, want primary cleanup failure", firstCloseErr)
	}
	if got := failingPrimaryCleanupCalls.Load(); got != 2 {
		t.Fatalf("failing primary cleanup calls after first Close = %d, want 2", got)
	}
	if got := successfulPrimaryCleanupCalls.Load(); got != 1 {
		t.Fatalf("successful primary cleanup calls after first Close = %d, want 1", got)
	}
	if got := dependencyCleanupCalls.Load(); got != 0 {
		t.Fatalf("shared dependency cleanup after first Close = %d, want retained while failed parent owns it", got)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after partially failed Close: %v", err)
	}

	if err := manager.Close(context.Background()); err != nil {
		t.Fatalf("second Close after primary cleanup recovery: %v", err)
	}
	if got := failingPrimaryCleanupCalls.Load(); got != 3 {
		t.Fatalf("failing primary cleanup calls after recovery = %d, want 3", got)
	}
	if got := successfulPrimaryCleanupCalls.Load(); got != 1 {
		t.Fatalf("successful sibling cleanup repeated by Close retry = %d, want 1", got)
	}
	if got := dependencyFactoryCalls.Load(); got != 1 {
		t.Fatalf("shared dependency factory calls = %d, want 1", got)
	}
	if got := dependencyCleanupCalls.Load(); got != 1 {
		t.Fatalf("shared dependency cleanup calls after Close recovery = %d, want 1", got)
	}
	if stats := manager.Stats(); stats.Entries != 0 || stats.ActiveLeases != 0 || stats.FailedCleanup != 0 || stats.Releasing != 0 || !stats.Closed {
		t.Fatalf("manager stats after Close recovery = %+v, want closed and fully drained", stats)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after Close recovery: %v", err)
	}
}


func TestResourceManagerCloseRetriesSharedDependencyOnLaterCloseWithoutRepeatingParents(t *testing.T) {
	manager := NewResourceManager()
	var dependencyFactoryCalls, dependencyCleanupCalls atomic.Int32
	var firstPrimaryCleanupCalls, secondPrimaryCleanupCalls atomic.Int32
	dependency := ResourceDependency{
		PoolName: "infra",
		Key: "shared",
		Factory: func(context.Context) (any, func(context.Context) error, error) {
			dependencyFactoryCalls.Add(1)
			return "shared", func(context.Context) error {
				// The final parent release attempts cleanup twice (the initial
				// release and its immediate recovery). The first Close makes one
				// further attempt; the next Close must then recover it.
				if dependencyCleanupCalls.Add(1) <= 3 {
					return errors.New("shared dependency cleanup temporarily unavailable")
				}
				return nil
			}, nil
		},
	}
	firstLease, _, err := manager.AcquireWithDependencies(context.Background(), "apps", "first", "first-owner", []ResourceDependency{dependency},
		func(context.Context) (any, func(context.Context) error, error) {
			return "first", func(context.Context) error { firstPrimaryCleanupCalls.Add(1); return nil }, nil
		})
	if err != nil {
		t.Fatalf("acquire first parent: %v", err)
	}
	secondLease, _, err := manager.AcquireWithDependencies(context.Background(), "apps", "second", "second-owner", []ResourceDependency{dependency},
		func(context.Context) (any, func(context.Context) error, error) {
			return "second", func(context.Context) error { secondPrimaryCleanupCalls.Add(1); return nil }, nil
		})
	if err != nil {
		t.Fatalf("acquire second parent: %v", err)
	}
	if err := firstLease.Release(context.Background()); err != nil {
		t.Fatalf("release first parent while shared dependency remains referenced: %v", err)
	}
	if err := secondLease.Release(context.Background()); !errors.Is(err, errResourceManagerDependencyCleanup) {
		t.Fatalf("final parent release error = %v, want shared dependency cleanup failure", err)
	}

	firstCloseErr := manager.Close(context.Background())
	if firstCloseErr == nil || !strings.Contains(firstCloseErr.Error(), "shared dependency cleanup temporarily unavailable") {
		t.Fatalf("first Close error = %v, want shared dependency cleanup failure", firstCloseErr)
	}
	if got := firstPrimaryCleanupCalls.Load(); got != 1 {
		t.Fatalf("first primary cleanup calls after failed Close = %d, want 1", got)
	}
	if got := secondPrimaryCleanupCalls.Load(); got != 1 {
		t.Fatalf("second primary cleanup calls after failed Close = %d, want 1", got)
	}
	if got := dependencyFactoryCalls.Load(); got != 1 {
		t.Fatalf("shared dependency factory calls = %d, want 1", got)
	}
	if got := dependencyCleanupCalls.Load(); got != 3 {
		t.Fatalf("shared dependency cleanup attempts through first Close = %d, want 3", got)
	}
	if stats := manager.Stats(); stats.Entries != 1 || stats.FailedCleanup != 1 || stats.ActiveLeases != 0 {
		t.Fatalf("manager stats after first Close = %+v, want only failed shared dependency retained", stats)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after first Close: %v", err)
	}

	if err := manager.Close(context.Background()); err != nil {
		t.Fatalf("second Close should recover shared dependency: %v", err)
	}
	if got := firstPrimaryCleanupCalls.Load(); got != 1 {
		t.Fatalf("first primary cleanup repeated during Close recovery = %d, want 1", got)
	}
	if got := secondPrimaryCleanupCalls.Load(); got != 1 {
		t.Fatalf("second primary cleanup repeated during Close recovery = %d, want 1", got)
	}
	if got := dependencyCleanupCalls.Load(); got != 4 {
		t.Fatalf("shared dependency cleanup attempts after recovery = %d, want 4", got)
	}
	if stats := manager.Stats(); stats.Entries != 0 || stats.ActiveLeases != 0 || stats.FailedCleanup != 0 || stats.Releasing != 0 || !stats.Closed {
		t.Fatalf("manager stats after second Close = %+v, want closed and fully drained", stats)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after second Close: %v", err)
	}
}


func TestResourceManagerCloseAggregatesCrossPoolFailuresAndRecoversOnlyFailedEntries(t *testing.T) {
	manager := NewResourceManager()
	var allowRecovery atomic.Bool
	var alphaCalls, betaCalls, healthyCalls atomic.Int32
	alphaErr := errors.New("alpha pool cleanup unavailable")
	betaErr := errors.New("beta pool cleanup unavailable")
	acquire := func(pool, key string, calls *atomic.Int32, failure error) {
		t.Helper()
		lease, _, err := manager.Acquire(context.Background(), pool, key, func(context.Context) (any, func(context.Context) error, error) {
			return key, func(context.Context) error {
				calls.Add(1)
				if !allowRecovery.Load() && failure != nil {
					return failure
				}
				return nil
			}, nil
		})
		if err != nil {
			t.Fatalf("acquire %s/%s: %v", pool, key, err)
		}
		if failure != nil {
			if err := lease.Release(context.Background()); !errors.Is(err, failure) {
				t.Fatalf("initial release %s/%s error = %v, want %v", pool, key, err, failure)
			}
		} else if err := lease.Release(context.Background()); err != nil {
			t.Fatalf("release successful resource %s/%s: %v", pool, key, err)
		}
	}
	acquire("zeta", "failed-zeta", &betaCalls, betaErr)
	acquire("alpha", "failed-alpha", &alphaCalls, alphaErr)
	acquire("middle", "healthy", &healthyCalls, nil)

	closeErr := manager.Close(context.Background())
	if !errors.Is(closeErr, alphaErr) || !errors.Is(closeErr, betaErr) {
		t.Fatalf("first Close error = %v, want both cross-pool cleanup failures", closeErr)
	}
	if got := alphaCalls.Load(); got != 2 {
		t.Fatalf("alpha cleanup calls after failed Close = %d, want exactly initial failure and one Close retry", got)
	}
	if got := betaCalls.Load(); got != 2 {
		t.Fatalf("beta cleanup calls after failed Close = %d, want exactly initial failure and one Close retry", got)
	}
	if got := healthyCalls.Load(); got != 1 {
		t.Fatalf("healthy cleanup calls after failed Close = %d, want exactly 1", got)
	}
	if stats := manager.Stats(); stats.Entries != 2 || stats.FailedCleanup != 2 || stats.ActiveLeases != 0 {
		t.Fatalf("manager stats after aggregated failures = %+v, want only two failed entries retained", stats)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after aggregated failures: %v", err)
	}

	alphaBefore, betaBefore := alphaCalls.Load(), betaCalls.Load()
	allowRecovery.Store(true)
	if err := manager.Close(context.Background()); err != nil {
		t.Fatalf("second Close should recover both failed pools: %v", err)
	}
	if got := alphaCalls.Load(); got != alphaBefore+1 {
		t.Fatalf("alpha cleanup calls during recovery = %d, want one retry", got-alphaBefore)
	}
	if got := betaCalls.Load(); got != betaBefore+1 {
		t.Fatalf("beta cleanup calls during recovery = %d, want one retry", got-betaBefore)
	}
	if got := healthyCalls.Load(); got != 1 {
		t.Fatalf("healthy cleanup repeated during recovery: calls = %d, want 1", got)
	}
	if stats := manager.Stats(); stats.Entries != 0 || stats.ActiveLeases != 0 || stats.FailedCleanup != 0 || stats.Releasing != 0 || !stats.Closed {
		t.Fatalf("manager stats after cross-pool recovery = %+v, want closed and fully drained", stats)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after cross-pool recovery: %v", err)
	}
}

func TestResourceManagerDistinctPrimariesShareDependencyLease(t *testing.T) {
	manager := NewResourceManager()
	var dependencyFactoryCalls, dependencyCleanupCalls atomic.Int32
	dependency := ResourceDependency{
		PoolName: "infra",
		Key: "shared",
		Owner: "shared-owner",
		Factory: func(context.Context) (any, func(context.Context) error, error) {
			dependencyFactoryCalls.Add(1)
			return "shared", func(context.Context) error {
				dependencyCleanupCalls.Add(1)
				return nil
			}, nil
		},
	}
	primaryFactory := func(context.Context) (any, func(context.Context) error, error) {
		return "primary", func(context.Context) error { return nil }, nil
	}
	first, _, err := manager.AcquireWithDependencies(context.Background(), "apps", "first", "first-owner", []ResourceDependency{dependency}, primaryFactory)
	if err != nil {
		t.Fatal(err)
	}
	second, _, err := manager.AcquireWithDependencies(context.Background(), "apps", "second", "second-owner", []ResourceDependency{dependency}, primaryFactory)
	if err != nil {
		t.Fatal(err)
	}
	if got := dependencyFactoryCalls.Load(); got != 1 {
		t.Fatalf("shared dependency factory calls = %d, want 1", got)
	}
	if stats := manager.Stats(); stats.ActiveLeases != 4 || stats.Entries != 3 {
		t.Fatalf("stats with two primaries = %+v, want 4 leases across 3 entries (two primary leases and two shared-dependency references)", stats)
	}
	if err := first.Release(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := dependencyCleanupCalls.Load(); got != 0 {
		t.Fatalf("shared dependency cleaned while second primary still holds it: calls=%d", got)
	}
	if stats := manager.Stats(); stats.ActiveLeases != 2 || stats.Entries != 2 {
		t.Fatalf("stats after first primary release = %+v, want second primary and shared dependency", stats)
	}
	if err := second.Release(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := dependencyCleanupCalls.Load(); got != 1 {
		t.Fatalf("shared dependency cleanup calls = %d, want 1", got)
	}
	if stats := manager.Stats(); stats.ActiveLeases != 0 || stats.Entries != 0 {
		t.Fatalf("stats after final release = %+v, want no remaining resources", stats)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after shared dependency release: %v", err)
	}
}

func TestResourceManagerExistingPrimaryDoesNotRetainExtraDependencyLeases(t *testing.T) {
	manager := NewResourceManager()
	factory := func(context.Context) (any, func(context.Context) error, error) {
		return "value", func(context.Context) error { return nil }, nil
	}
	first, _, err := manager.AcquireWithDependencies(context.Background(), "app", "primary", "", []ResourceDependency{
		{PoolName: "infra", Key: "dependency", Factory: factory},
	}, factory)
	if err != nil { t.Fatal(err) }
	second, _, err := manager.AcquireWithDependencies(context.Background(), "app", "primary", "", []ResourceDependency{
		{PoolName: "infra", Key: "dependency", Factory: factory},
	}, factory)
	if err != nil { t.Fatal(err) }
	if stats := manager.Stats(); stats.ActiveLeases != 3 { t.Fatalf("shared acquire stats = %+v; want primary x2 + dependency x1", stats) }
	if err := second.Release(context.Background()); err != nil { t.Fatal(err) }
	if stats := manager.Stats(); stats.ActiveLeases != 2 { t.Fatalf("after second release = %+v; want primary + dependency", stats) }
	if err := first.Release(context.Background()); err != nil { t.Fatal(err) }
	if stats := manager.Stats(); stats.ActiveLeases != 0 { t.Fatalf("after final release = %+v", stats) }
}


func TestResourceManagerDependencyCleanupFailureCanBeRetried(t *testing.T) {
	manager := NewResourceManager()
	var primaryCalls, dependencyCalls atomic.Int32
	lease, _, err := manager.AcquireWithDependencies(context.Background(), "app", "service", "", []ResourceDependency{
		{PoolName: "infra", Key: "database", Factory: func(context.Context) (any, func(context.Context) error, error) {
			return "db", func(context.Context) error {
				if dependencyCalls.Add(1) == 1 { return errors.New("database close failed") }
				return nil
			}, nil
		}},
	}, func(context.Context) (any, func(context.Context) error, error) {
		return "service", func(context.Context) error { primaryCalls.Add(1); return nil }, nil
	})
	if err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); !errors.Is(err, errResourceManagerDependencyCleanup) {
		infraPool, _ := manager.Pool("infra")
		appPool, _ := manager.Pool("app")
		t.Fatalf("expected original dependency cleanup failure after immediate recovery: err=%v type=%T matchesSentinel=%v manager=%+v app=%+v/%+v infra=%+v/%+v graph=%+v audit=%+v",
			err, err, errors.Is(err, errResourceManagerDependencyCleanup), manager.Stats(),
			appPool.Stats(), appPool.ResourceStatuses(), infraPool.Stats(), infraPool.ResourceStatuses(),
			manager.DependencyGraph(), manager.AuditEvents(0))
	}
	if dependencyCalls.Load() != 2 || primaryCalls.Load() != 1 {
		t.Fatalf("cleanup calls after immediate recovery primary=%d dependency=%d; want 1 and 2", primaryCalls.Load(), dependencyCalls.Load())
	}
	if err := manager.RetryCleanup(context.Background(), "app", "service"); err != nil {
		t.Fatalf("retry retained parent cleanup after dependency recovery: %v; stats=%+v leaks=%+v graph=%+v audit=%+v",
			err, manager.Stats(), manager.Leaks(0), manager.DependencyGraph(), manager.AuditEvents(0))
	}
	if stats := manager.Stats(); stats.Entries != 0 || stats.ActiveLeases != 0 {
		t.Fatalf("stats after dependency recovery = %+v", stats)
	}
}

func TestEvaluationSessionAcquireResourceWithDependencies(t *testing.T) {
	manager := NewResourceManager()
	session := newResourceTestSession(t, 806)
	var order []string
	lease, _, err := session.AcquireResourceWithDependencies(context.Background(), manager, "app", "service", []ResourceDependency{
		{PoolName: "infra", Key: "db", Factory: func(context.Context) (any, func(context.Context) error, error) {
			return "db", func(context.Context) error { order = append(order, "db"); return nil }, nil
		}},
	}, func(context.Context) (any, func(context.Context) error, error) {
		return "service", func(context.Context) error { order = append(order, "service"); return nil }, nil
	})
	if err != nil { t.Fatal(err) }
	if err := session.Close(context.Background()); err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(order, []string{"service", "db"}) { t.Fatalf("cleanup order = %v", order) }
	if err := lease.Release(context.Background()); err != nil { t.Fatal(err) }
}


func TestResourceManagerDependencyRetryDoesNotRepeatSuccessfulPrimaryCleanup(t *testing.T) {
	manager := NewResourceManager()
	var primaryCalls, dependencyCalls atomic.Int32
	lease, _, err := manager.AcquireWithDependencies(context.Background(), "app", "service", "", []ResourceDependency{
		{PoolName: "infra", Key: "database", Factory: func(context.Context) (any, func(context.Context) error, error) {
			return "db", func(context.Context) error {
				if dependencyCalls.Add(1) < 3 { return errors.New("database close still failing") }
				return nil
			}, nil
		}},
	}, func(context.Context) (any, func(context.Context) error, error) {
		return "service", func(context.Context) error { primaryCalls.Add(1); return nil }, nil
	})
	if err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); err == nil { t.Fatal("expected dependency cleanup failure") }
	if primaryCalls.Load() != 1 || dependencyCalls.Load() != 2 {
		t.Fatalf("initial cleanup calls primary=%d dependency=%d", primaryCalls.Load(), dependencyCalls.Load())
	}
	if err := manager.RetryCleanup(context.Background(), "app", "service"); err != nil { t.Fatal(err) }
	if primaryCalls.Load() != 1 || dependencyCalls.Load() != 3 {
		t.Fatalf("retry repeated primary cleanup: primary=%d dependency=%d", primaryCalls.Load(), dependencyCalls.Load())
	}
	if stats := manager.Stats(); stats.Entries != 0 || stats.FailedCleanup != 0 {
		t.Fatalf("stats after retry = %+v", stats)
	}
}


func TestResourceManagerDependencyGraphSnapshotIsStableAndTopological(t *testing.T) {
	manager := NewResourceManager()
	factory := func(context.Context) (any, func(context.Context) error, error) {
		return "value", func(context.Context) error { return nil }, nil
	}
	for _, spec := range []struct{ key string; deps []ResourceDependency }{
		{"application", []ResourceDependency{{PoolName:"infra",Key:"database",Factory:factory},{PoolName:"infra",Key:"network",Factory:factory}}},
		{"database", []ResourceDependency{{PoolName:"infra",Key:"network",Factory:factory}}},
	} {
		lease, _, err := manager.AcquireWithDependencies(context.Background(),"app",spec.key,"graph-test",spec.deps,factory)
		if err != nil { t.Fatal(err) }
		if err := lease.Release(context.Background()); err != nil { t.Fatal(err) }
	}
	graph := manager.DependencyGraph()
	wantNodes := []ResourceGraphNode{{Pool:"app",Key:"application"},{Pool:"app",Key:"database"},{Pool:"infra",Key:"network"},{Pool:"infra",Key:"database"}}
	if len(graph.Nodes) != 4 || len(graph.Edges) != 3 || len(graph.TopologicalOrder) != 4 {
		t.Fatalf("unexpected graph shape: %+v", graph)
	}
	position := make(map[ResourceGraphNode]int)
	for i,node := range graph.TopologicalOrder { position[node] = i }
	for _, edge := range graph.Edges {
		if position[edge.From] >= position[edge.To] { t.Fatalf("dependent must precede dependency in cleanup order: %+v / %+v", graph, edge) }
	}
	first := manager.DependencyGraph()
	second := manager.DependencyGraph()
	if !reflect.DeepEqual(first,second) { t.Fatalf("graph snapshot is not stable: %+v vs %+v",first,second) }
	graph.Nodes[0].Key = "mutated"
	if manager.DependencyGraph().Nodes[0].Key == "mutated" { t.Fatal("graph snapshot aliases manager state") }
	_ = wantNodes
}

func TestResourceManagerAuditEventsAreOrderedDetachedAndFilterable(t *testing.T) {
	manager := NewResourceManager()
	factory := func(context.Context) (any, func(context.Context) error, error) {
		return "value", func(context.Context) error { return nil }, nil
	}
	lease, _, err := manager.AcquireWithDependencies(context.Background(),"app","service","audit-owner",[]ResourceDependency{
		{PoolName:"infra",Key:"db",Owner:"db-owner",Factory:factory},
	},factory)
	if err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); err != nil { t.Fatal(err) }
	events := manager.AuditEvents(0)
	if len(events) < 6 { t.Fatalf("audit events = %d, want dependency/acquire/cleanup events",len(events)) }
	for i:=1;i<len(events);i++ {
		if events[i].Sequence <= events[i-1].Sequence { t.Fatalf("audit sequence not increasing: %+v",events) }
	}
	filtered := manager.AuditEvents(events[len(events)-2].Sequence)
	if len(filtered) != 1 || filtered[0].Sequence != events[len(events)-1].Sequence {
		t.Fatalf("filtered events = %+v, want only the final event", filtered)
	}
	events[0].Action = "tampered"
	if manager.AuditEvents(0)[0].Action == "tampered" { t.Fatal("audit snapshot aliases manager state") }
	if got := manager.Stats().AuditEvents; got != len(manager.AuditEvents(0)) { t.Fatalf("audit stat = %d",got) }
}

func TestResourceManagerAuditBufferIsBounded(t *testing.T) {
	manager := NewResourceManager()
	manager.mu.Lock()
	manager.auditLimit = 3
	manager.mu.Unlock()
	for i:=0;i<8;i++ { manager.recordAudit("test","","","",nil) }
	events := manager.AuditEvents(0)
	if len(events) != 3 { t.Fatalf("audit buffer length = %d, want 3",len(events)) }
	if events[0].Sequence != 6 || events[2].Sequence != 8 { t.Fatalf("bounded audit sequence = %+v",events) }
}


func TestResourceManagerRejectsConflictingDependencyDeclarations(t *testing.T) {
	manager := NewResourceManager()
	factory := func(context.Context) (any, func(context.Context) error, error) {
		return "value", func(context.Context) error { return nil }, nil
	}
	first, _, err := manager.AcquireWithDependencies(context.Background(),"app","service","",[]ResourceDependency{
		{PoolName:"infra",Key:"database",Factory:factory},
	},factory)
	if err != nil { t.Fatal(err) }
	if err := first.Release(context.Background()); err != nil { t.Fatal(err) }
	_, _, err = manager.AcquireWithDependencies(context.Background(),"app","service","",[]ResourceDependency{
		{PoolName:"infra",Key:"network",Factory:factory},
	},factory)
	if err == nil || !strings.Contains(err.Error(),"different dependency set") {
		t.Fatalf("conflicting dependency declaration error = %v",err)
	}
	graph := manager.DependencyGraph()
	if len(graph.Edges) != 1 || graph.Edges[0].To.Key != "database" {
		t.Fatalf("conflicting declaration changed graph: %+v",graph)
	}
}

func TestResourceManagerAllowsRepeatedIdenticalDependencyDeclarations(t *testing.T) {
	manager := NewResourceManager()
	factory := func(context.Context) (any, func(context.Context) error, error) {
		return "value", func(context.Context) error { return nil }, nil
	}
	deps := []ResourceDependency{{PoolName:"infra",Key:"database",Factory:factory}}
	for i:=0;i<2;i++ {
		lease, _, err := manager.AcquireWithDependencies(context.Background(),"app","service","",deps,factory)
		if err != nil { t.Fatal(err) }
		if err := lease.Release(context.Background()); err != nil { t.Fatal(err) }
	}
	if got := len(manager.DependencyGraph().Edges); got != 1 { t.Fatalf("edge count = %d, want 1",got) }
}


func TestResourceManagerCloseUsesDependencyAwareDeterministicPoolOrder(t *testing.T) {
	manager := NewResourceManager()
	for _, name := range []string{"z-unused","infra","app","cache"} {
		if _, err := manager.Pool(name); err != nil { t.Fatal(err) }
	}
	if err := manager.addDependencyEdges(resourceNode{pool:"app",key:"service"}, []ResourceDependency{
		{PoolName:"infra",Key:"database",Factory:func(context.Context)(any,func(context.Context)error,error){return nil,func(context.Context)error{return nil},nil}},
		{PoolName:"cache",Key:"redis",Factory:func(context.Context)(any,func(context.Context)error,error){return nil,func(context.Context)error{return nil},nil}},
	}); err != nil { t.Fatal(err) }
	if err := manager.Close(context.Background()); err != nil { t.Fatal(err) }
	var got []string
	for _, event := range manager.AuditEvents(0) {
		if event.Action == "pool-close-start" { got = append(got,event.Pool) }
	}
	want := []string{"app","cache","infra","z-unused"}
	if !reflect.DeepEqual(got,want) { t.Fatalf("pool close order = %v, want %v",got,want) }
}


func TestResourceManagerCloseRecoversSharedDependencyAfterAllParentsDrain(t *testing.T) {
	manager := NewResourceManager()
	var dependencyFactoryCalls, dependencyCleanupCalls atomic.Int32
	var alphaCleanupCalls, betaCleanupCalls atomic.Int32
	dependency := ResourceDependency{
		PoolName: "infra",
		Key: "shared-database",
		Owner: "database-owner",
		Factory: func(context.Context) (any, func(context.Context) error, error) {
			dependencyFactoryCalls.Add(1)
			return "database", func(context.Context) error {
				if dependencyCleanupCalls.Add(1) == 1 {
					return errors.New("transient shared database cleanup failure")
				}
				return nil
			}, nil
		},
	}
	alphaLease, _, err := manager.AcquireWithDependencies(context.Background(), "alpha", "service", "alpha-owner", []ResourceDependency{dependency},
		func(context.Context) (any, func(context.Context) error, error) {
			return "alpha", func(context.Context) error { alphaCleanupCalls.Add(1); return nil }, nil
		})
	if err != nil {
		t.Fatalf("acquire alpha service: %v", err)
	}
	betaLease, _, err := manager.AcquireWithDependencies(context.Background(), "beta", "service", "beta-owner", []ResourceDependency{dependency},
		func(context.Context) (any, func(context.Context) error, error) {
			return "beta", func(context.Context) error { betaCleanupCalls.Add(1); return nil }, nil
		})
	if err != nil {
		t.Fatalf("acquire beta service: %v", err)
	}
	if got := dependencyFactoryCalls.Load(); got != 1 {
		t.Fatalf("shared dependency factory calls = %d, want 1", got)
	}

	if err := alphaLease.Release(context.Background()); err != nil {
		t.Fatalf("release alpha parent while shared dependency remains referenced: %v", err)
	}
	if err := betaLease.Release(context.Background()); !errors.Is(err, errResourceManagerDependencyCleanup) {
		alphaPool, _ := manager.Pool("alpha")
		betaPool, _ := manager.Pool("beta")
		infraPool, _ := manager.Pool("infra")
		t.Fatalf("expected transient shared dependency cleanup failure after both parents drain: err=%v matchesSentinel=%v manager=%+v alpha=%+v/%+v beta=%+v/%+v infra=%+v/%+v graph=%+v audit=%+v",
			err, errors.Is(err, errResourceManagerDependencyCleanup), manager.Stats(),
			alphaPool.Stats(), alphaPool.ResourceStatuses(), betaPool.Stats(), betaPool.ResourceStatuses(),
			infraPool.Stats(), infraPool.ResourceStatuses(), manager.DependencyGraph(), manager.AuditEvents(0))
	}
	if leaks := manager.Leaks(0); len(leaks) != 0 {
		alphaPool, _ := manager.Pool("alpha")
		betaPool, _ := manager.Pool("beta")
		infraPool, _ := manager.Pool("infra")
		t.Fatalf("all parent Releases returned but active leases remain: leaks=%+v manager=%+v alpha=%+v/%+v beta=%+v/%+v infra=%+v/%+v graph=%+v audit=%+v",
			leaks, manager.Stats(), alphaPool.Stats(), alphaPool.ResourceStatuses(),
			betaPool.Stats(), betaPool.ResourceStatuses(), infraPool.Stats(), infraPool.ResourceStatuses(),
			manager.DependencyGraph(), manager.AuditEvents(0))
	}
	if err := manager.Close(context.Background()); err != nil {
		alphaPool, _ := manager.Pool("alpha")
		betaPool, _ := manager.Pool("beta")
		infraPool, _ := manager.Pool("infra")
		t.Fatalf("Close should recover the shared dependency after both parent leases drain: %v; manager=%+v leaks=%+v alpha=%+v/%+v beta=%+v/%+v infra=%+v/%+v graph=%+v audit=%+v",
			err, manager.Stats(), manager.Leaks(0),
			alphaPool.Stats(), alphaPool.ResourceStatuses(),
			betaPool.Stats(), betaPool.ResourceStatuses(),
			infraPool.Stats(), infraPool.ResourceStatuses(),
			manager.DependencyGraph(), manager.AuditEvents(0))
	}
	if got := alphaCleanupCalls.Load(); got != 1 {
		t.Fatalf("alpha primary cleanup calls = %d, want 1", got)
	}
	if got := betaCleanupCalls.Load(); got != 1 {
		t.Fatalf("beta primary cleanup calls = %d, want 1", got)
	}
	if got := dependencyCleanupCalls.Load(); got != 2 {
		t.Fatalf("shared dependency cleanup calls = %d, want one failed attempt and one recovery", got)
	}
	if stats := manager.Stats(); stats.Entries != 0 || stats.ActiveLeases != 0 || stats.FailedCleanup != 0 || !stats.Closed {
		t.Fatalf("manager stats after shared dependency shutdown recovery = %+v, want closed and fully drained", stats)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after shared dependency shutdown recovery: %v", err)
	}
}

func TestResourceManagerCloseDoesNotHideFailedDependencyPool(t *testing.T) {
	manager := NewResourceManager()
	var dependencyCalls atomic.Int32
	lease, _, err := manager.AcquireWithDependencies(context.Background(), "app", "service", "owner", []ResourceDependency{
		{PoolName: "infra", Key: "database", Factory: func(context.Context) (any, func(context.Context) error, error) {
			return "db", func(context.Context) error {
				dependencyCalls.Add(1)
				return errors.New("database cleanup remains unavailable")
			}, nil
		}},
	}, func(context.Context) (any, func(context.Context) error, error) {
		return "service", func(context.Context) error { return nil }, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := lease.Release(context.Background()); err == nil {
		t.Fatal("primary release unexpectedly succeeded with a persistently failing dependency")
	}
	if err := manager.Close(context.Background()); err == nil {
		t.Fatal("Close unexpectedly succeeded with a persistently failing dependency")
	}
	if got := dependencyCalls.Load(); got != 4 {
		t.Fatalf("dependency cleanup calls = %d, want initial release, immediate retry, parent-pool retry, and dependency-pool close", got)
	}
	var recovered, failed bool
	for _, event := range manager.AuditEvents(0) {
		if event.Action == "dependency-release-recovered" {
			recovered = true
		}
		if event.Action == "dependency-release-failed" {
			failed = true
		}
	}
	if recovered {
		t.Fatal("manager recorded dependency recovery while its cleanup remained failed")
	}
	if !failed {
		t.Fatal("manager did not record the failed dependency release")
	}
	if stats := manager.Stats(); stats.FailedCleanup != 2 || stats.Entries != 2 {
		t.Fatalf("manager stats after failed dependency shutdown = %+v, want retained primary and dependency entries", stats)
	}
}

func TestResourceManagerCloseRetriesDependentPoolAfterDependencyProgress(t *testing.T) {
	manager := NewResourceManager()
	var dependencyCalls, primaryCalls atomic.Int32
	lease, _, err := manager.AcquireWithDependencies(context.Background(), "app", "service", "owner", []ResourceDependency{
		{PoolName: "infra", Key: "database", Factory: func(context.Context) (any, func(context.Context) error, error) {
			return "db", func(context.Context) error {
				if dependencyCalls.Add(1) < 3 {
					return errors.New("temporary database cleanup failure")
				}
				return nil
			}, nil
		}},
	}, func(context.Context) (any, func(context.Context) error, error) {
		return "service", func(context.Context) error {
			primaryCalls.Add(1)
			return nil
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := lease.Release(context.Background()); err == nil {
		t.Fatal("primary release unexpectedly succeeded before dependency cleanup recovered")
	}
	if err := manager.Close(context.Background()); err != nil {
		t.Fatalf("Close should recover the dependent pool after dependency cleanup progresses: %v", err)
	}
	if got := dependencyCalls.Load(); got != 3 {
		t.Fatalf("dependency cleanup calls = %d, want initial release, immediate retry, and dependency-pool close", got)
	}
	if got := primaryCalls.Load(); got != 1 {
		t.Fatalf("primary cleanup calls = %d, want 1", got)
	}
	if stats := manager.Stats(); stats.Entries != 0 || stats.FailedCleanup != 0 {
		t.Fatalf("resources remain after cross-pool recovery: %+v", stats)
	}
}

func TestResourceManagerCloseRetriesFailedPoolAndAuditsOutcome(t *testing.T) {
	manager := NewResourceManager()
	var calls atomic.Int32
	lease, _, err := manager.Acquire(context.Background(),"pool","item",func(context.Context)(any,func(context.Context)error,error){
		return "value",func(context.Context)error{
			if calls.Add(1)==1 { return errors.New("first cleanup fails") }
			return nil
		},nil
	})
	if err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); err == nil { t.Fatal("expected first cleanup failure") }
	if err := manager.Close(context.Background()); err != nil { t.Fatal(err) }
	actions := make(map[string]int)
	for _, event := range manager.AuditEvents(0) { actions[event.Action]++ }
	if actions["pool-close-start"] != 1 || actions["pool-close-finished"] != 1 {
		t.Fatalf("missing close audit transitions: %+v",actions)
	}
}


func TestResourceManagerDependencyRollbackPreservesContextValues(t *testing.T) {
	type contextKey struct{}
	key := contextKey{}
	ctx := context.WithValue(context.Background(),key,"rollback-marker")
	manager := NewResourceManager()
	var cleanupValue any
	dependencyFactory := func(context.Context)(any,func(context.Context)error,error){
		return "dependency",func(cleanupCtx context.Context)error{
			cleanupValue = cleanupCtx.Value(key)
			return nil
		},nil
	}
	_,_,err := manager.AcquireWithDependencies(ctx,"app","service","",[]ResourceDependency{
		{PoolName:"infra",Key:"database",Factory:dependencyFactory},
		{PoolName:"infra",Key:"network",Factory:func(context.Context)(any,func(context.Context)error,error){
			return nil,nil,errors.New("dependency creation failed")
		}},
	},func(context.Context)(any,func(context.Context)error,error){
		t.Fatal("primary factory must not run")
		return nil,nil,nil
	})
	if err == nil { t.Fatal("expected dependency acquisition failure") }
	if cleanupValue != "rollback-marker" { t.Fatalf("rollback context value = %v",cleanupValue) }
}

func TestResourceRollbackContextPreservesValuesAndDetachesCancellation(t *testing.T) {
	type contextKey struct{}
	key := contextKey{}
	base := context.WithValue(context.Background(),key,"preserved")
	ctx,cancel := context.WithCancel(base)
	cancel()
	rollbackCtx := resourceRollbackContext(ctx)
	if rollbackCtx.Value(key) != "preserved" { t.Fatalf("rollback context value = %v",rollbackCtx.Value(key)) }
	if err := rollbackCtx.Err(); err != nil { t.Fatalf("rollback context unexpectedly canceled: %v",err) }
	if _,ok := rollbackCtx.Deadline(); ok { t.Fatal("rollback context should not retain an expired deadline") }
}



func TestEvaluationSessionRegistrationFailureUsesRollbackContext(t *testing.T) {
	type contextKey struct{}
	key := contextKey{}
	session := newResourceTestSession(t, 9902)
	if err := session.Close(context.Background()); err != nil { t.Fatal(err) }
	ctx := context.WithValue(context.Background(),key,"session-rollback-marker")
	var cleanupValue any
	_,_,err := session.AcquireResource(ctx,NewResourceManager(),"pool","resource",func(context.Context)(any,func(context.Context)error,error){
		return "value",func(cleanupCtx context.Context)error{
			cleanupValue = cleanupCtx.Value(key)
			if cleanupCtx.Err() != nil { return cleanupCtx.Err() }
			return nil
		},nil
	})
	if err == nil { t.Fatal("expected registration failure on closed session") }
	if cleanupValue != "session-rollback-marker" {
		t.Fatalf("rollback cleanup context value = %v",cleanupValue)
	}
}

// P10-195: a cache-hit primary does not invoke its wrapped factory, so the
// temporary dependency leases must be released with the caller's rollback context.
func TestAcquireWithDependenciesCacheHitPreservesDependencyReleaseContext(t *testing.T) {
	type contextKey struct{}
	key := contextKey{}
	manager := NewResourceManager()
	primaryLease, _, err := manager.AcquireOwned(context.Background(), "app", "cached-primary", "existing-owner", func(context.Context) (any, func(context.Context) error, error) {
		return "cached", func(context.Context) error { return nil }, nil
	})
	if err != nil { t.Fatal(err) }
	defer func() { if err := primaryLease.Release(context.Background()); err != nil { t.Errorf("release primary: %v", err) } }()
	ctx := context.WithValue(context.Background(), key, "cache-hit-request")
	var cleanupValue any
	dependencyFactory := func(context.Context) (any, func(context.Context) error, error) {
		return "temporary-dependency", func(cleanupCtx context.Context) error {
			cleanupValue = cleanupCtx.Value(key)
			if cleanupCtx.Err() != nil { return cleanupCtx.Err() }
			return nil
		}, nil
	}
	lease, value, err := manager.AcquireWithDependencies(ctx, "app", "cached-primary", "second-owner", []ResourceDependency{
		{PoolName: "infra", Key: "temporary", Owner: "second-owner", Factory: dependencyFactory},
	}, func(context.Context) (any, func(context.Context) error, error) {
		t.Fatal("primary factory must not run for a cache hit")
		return nil, nil, nil
	})
	if err != nil { t.Fatal(err) }
	if value != "cached" { t.Fatalf("cached primary value = %v, want cached", value) }
	if cleanupValue != "cache-hit-request" { t.Fatalf("dependency cleanup context value = %v", cleanupValue) }
	if err := lease.Release(context.Background()); err != nil { t.Fatal(err) }
	stats := manager.Stats()
	if stats.ActiveLeases != 1 { t.Fatalf("active leases = %d, want only original primary lease", stats.ActiveLeases) }
}

// P10-196: dependency chains release transitively in dependent-first order.
func TestResourceManagerNestedDependencyChainReleasesTransitively(t *testing.T) {
	manager := NewResourceManager()
	var order []string
	cleanup := func(name string) func(context.Context) error {
		return func(context.Context) error { order = append(order, name); return nil }
	}
	leafFactory := func(context.Context) (any, func(context.Context) error, error) { return "leaf", cleanup("leaf"), nil }
	middleFactory := func(context.Context) (any, func(context.Context) error, error) { return "middle", cleanup("middle"), nil }
	rootFactory := func(context.Context) (any, func(context.Context) error, error) { return "root", cleanup("root"), nil }
	middleLease, _, err := manager.AcquireWithDependencies(context.Background(), "services", "middle", "middle-owner", []ResourceDependency{
		{PoolName: "infra", Key: "leaf", Owner: "middle-owner", Factory: leafFactory},
	}, middleFactory)
	if err != nil { t.Fatal(err) }
	rootLease, _, err := manager.AcquireWithDependencies(context.Background(), "services", "root", "root-owner", []ResourceDependency{
		{PoolName: "services", Key: "middle", Owner: "root-owner", Factory: middleFactory},
	}, rootFactory)
	if err != nil { t.Fatal(err) }
	if err := middleLease.Release(context.Background()); err != nil { t.Fatal(err) }
	if len(order) != 0 { t.Fatalf("middle cleaned while root still holds it: %v", order) }
	if err := rootLease.Release(context.Background()); err != nil { t.Fatal(err) }
	want := []string{"root", "middle", "leaf"}
	if !reflect.DeepEqual(order, want) { t.Fatalf("cleanup order = %v, want %v", order, want) }
	stats := manager.Stats()
	if stats.ActiveLeases != 0 || stats.Entries != 0 { t.Fatalf("resources remain after transitive release: %+v", stats) }
}

func TestResourceManagerMultiHopCycleRejectionIsAtomic(t *testing.T) {
	manager := NewResourceManager()
	if err := manager.addDependencyEdges(resourceNode{pool: "app", key: "root"}, []ResourceDependency{{PoolName: "services", Key: "middle", Factory: func(context.Context) (any, func(context.Context) error, error) { return nil, func(context.Context) error { return nil }, nil }}}); err != nil { t.Fatal(err) }
	if err := manager.addDependencyEdges(resourceNode{pool: "services", key: "middle"}, []ResourceDependency{{PoolName: "infra", Key: "leaf", Factory: func(context.Context) (any, func(context.Context) error, error) { return nil, func(context.Context) error { return nil }, nil }}}); err != nil { t.Fatal(err) }
	err := manager.addDependencyEdges(resourceNode{pool: "infra", key: "leaf"}, []ResourceDependency{{PoolName: "app", Key: "root", Factory: func(context.Context) (any, func(context.Context) error, error) { return nil, func(context.Context) error { return nil }, nil }}})
	if err == nil || !strings.Contains(err.Error(), "creates a cycle") { t.Fatalf("multi-hop cycle error = %v", err) }
	graph := manager.DependencyGraph()
	if len(graph.Edges) != 2 { t.Fatalf("cycle rejection left %d edges, want 2: %+v", len(graph.Edges), graph.Edges) }
	if len(graph.TopologicalOrder) != 3 { t.Fatalf("topological order after rejection = %+v", graph.TopologicalOrder) }
}

// Concurrent manager shutdown calls must serialize around pool cleanup. The
// second caller should observe the completed close, not a transient busy pool.
func TestResourceManagerConcurrentCloseSerializesPoolCleanup(t *testing.T) {
	manager := NewResourceManager()
	var calls atomic.Int32
	entered := make(chan struct{})
	allowCleanup := make(chan struct{})
	lease, _, err := manager.Acquire(context.Background(), "workers", "shared", func(context.Context) (any, func(context.Context) error, error) {
		return "worker", func(context.Context) error {
			switch calls.Add(1) {
			case 1:
				return errors.New("initial cleanup failure")
			case 2:
				close(entered)
				<-allowCleanup
				return nil
			default:
				return nil
			}
		}, nil
	})
	if err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); err == nil { t.Fatal("expected initial cleanup failure") }
	firstDone := make(chan error, 1)
	go func() { firstDone <- manager.Close(context.Background()) }()
	select { case <-entered: case <-time.After(5 * time.Second): t.Fatal("first Close did not enter retry cleanup") }
	secondStarted := make(chan struct{})
	secondDone := make(chan error, 1)
	go func() { close(secondStarted); secondDone <- manager.Close(context.Background()) }()
	<-secondStarted
	select {
	case err := <-secondDone:
		t.Fatalf("second Close returned while first cleanup was in flight: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	close(allowCleanup)
	if err := <-firstDone; err != nil { t.Fatalf("first Close: %v", err) }
	if err := <-secondDone; err != nil { t.Fatalf("second Close: %v", err) }
	if calls.Load() != 2 { t.Fatalf("cleanup calls = %d, want 2", calls.Load()) }
}

func TestResourceManagerCloseWaitCanBeCanceled(t *testing.T) {
	manager := NewResourceManager()
	var calls atomic.Int32
	entered := make(chan struct{})
	allowCleanup := make(chan struct{})
	lease, _, err := manager.Acquire(context.Background(), "workers", "blocked", func(context.Context) (any, func(context.Context) error, error) {
		return "worker", func(context.Context) error {
			if calls.Add(1) == 1 { return errors.New("initial cleanup failure") }
			close(entered)
			<-allowCleanup
			return nil
		}, nil
	})
	if err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); err == nil { t.Fatal("expected initial cleanup failure") }
	firstDone := make(chan error, 1)
	go func() { firstDone <- manager.Close(context.Background()) }()
	select { case <-entered: case <-time.After(5 * time.Second): t.Fatal("first Close did not enter retry cleanup") }
	waitCtx, cancel := context.WithCancel(context.Background())
	secondStarted := make(chan struct{})
	secondDone := make(chan error, 1)
	go func() { close(secondStarted); secondDone <- manager.Close(waitCtx) }()
	<-secondStarted
	time.Sleep(25 * time.Millisecond)
	cancel()
	select {
	case err := <-secondDone:
		if !errors.Is(err, context.Canceled) { t.Fatalf("waiting Close error = %v, want context.Canceled", err) }
	case <-time.After(2 * time.Second):
		t.Fatal("waiting Close did not honor context cancellation")
	}
	close(allowCleanup)
	if err := <-firstDone; err != nil { t.Fatalf("first Close: %v", err) }
	closeEvents := 0
	for _, event := range manager.AuditEvents(0) {
		if event.Action == "manager-close" { closeEvents++ }
	}
	if closeEvents != 1 {
		t.Fatalf("manager-close audit events = %d, want only the first active shutdown", closeEvents)
	}
}

// Resource-pool aggregation can turn an acyclic resource graph into a
// cyclic pool graph. Closing pools must still make progress by cleaning idle
// entries independently, then revisit pools whose dependency leases drained.
func TestResourceManagerCloseResolvesCrossPoolAggregateCycle(t *testing.T) {
	manager := NewResourceManager()
	var cleaned []string
	cleanup := func(name string) func(context.Context) error {
		return func(context.Context) error { cleaned = append(cleaned, name); return nil }
	}
	alphaLease, _, err := manager.AcquireWithDependencies(context.Background(), "alpha", "root", "owner-a", []ResourceDependency{
		{PoolName: "beta", Key: "dependency", Factory: func(context.Context) (any, func(context.Context) error, error) {
			return "beta-dependency", cleanup("beta-dependency"), nil
		}},
	}, func(context.Context) (any, func(context.Context) error, error) {
		return "alpha-root", cleanup("alpha-root"), nil
	})
	if err != nil { t.Fatal(err) }
	betaLease, _, err := manager.AcquireWithDependencies(context.Background(), "beta", "root", "owner-b", []ResourceDependency{
		{PoolName: "alpha", Key: "dependency", Factory: func(context.Context) (any, func(context.Context) error, error) {
			return "alpha-dependency", cleanup("alpha-dependency"), nil
		}},
	}, func(context.Context) (any, func(context.Context) error, error) {
		return "beta-root", cleanup("beta-root"), nil
	})
	if err != nil { t.Fatal(err) }

	// Active leases still block shutdown; a partial pool drain must not
	// discard either side of the aggregate pool cycle.
	if err := manager.Close(context.Background()); !errors.Is(err, ErrResourcePoolBusy) {
		t.Fatalf("manager Close with active leases = %v, want ErrResourcePoolBusy", err)
	}
	if err := alphaLease.Release(context.Background()); err != nil { t.Fatal(err) }
	if err := betaLease.Release(context.Background()); err != nil { t.Fatal(err) }
	if err := manager.Close(context.Background()); err != nil {
		t.Fatalf("manager Close should drain cross-pool dependency leases: %v", err)
	}
	if !reflect.DeepEqual(cleaned, []string{"alpha-root", "beta-dependency", "beta-root", "alpha-dependency"}) &&
		!reflect.DeepEqual(cleaned, []string{"beta-root", "alpha-dependency", "alpha-root", "beta-dependency"}) {
		t.Fatalf("cleanup order = %v; expected each dependent before its dependency", cleaned)
	}
	stats := manager.Stats()
	if stats.Entries != 0 || stats.ActiveLeases != 0 || stats.FailedCleanup != 0 {
		t.Fatalf("resources remain after manager close: %+v", stats)
	}
}


func TestResourceManagerValidateChecksPoolsAndDependencyGraph(t *testing.T) {
	manager := NewResourceManager()
	if _, err := manager.Pool("alpha"); err != nil { t.Fatal(err) }
	if _, err := manager.Pool("beta"); err != nil { t.Fatal(err) }
	manager.mu.Lock()
	manager.dependencies[resourceNode{pool: "alpha", key: "a"}] = map[resourceNode]struct{}{{pool: "beta", key: "b"}: {}}
	manager.dependencyDeclared[resourceNode{pool: "alpha", key: "a"}] = true
	manager.dependencyCommitted[resourceNode{pool: "alpha", key: "a"}] = true
	manager.mu.Unlock()
	if err := manager.Validate(); err != nil { t.Fatalf("valid manager: %v", err) }

	manager.mu.Lock()
	manager.dependencies[resourceNode{pool: "beta", key: "b"}] = map[resourceNode]struct{}{{pool: "alpha", key: "a"}: {}}
	manager.dependencyDeclared[resourceNode{pool: "beta", key: "b"}] = true
	manager.dependencyCommitted[resourceNode{pool: "beta", key: "b"}] = true
	manager.mu.Unlock()
	if err := manager.Validate(); err == nil { t.Fatal("Validate accepted cyclic dependency graph") }
}

func TestResourceManagerValidateDetectsPoolLeaseMismatch(t *testing.T) {
	manager := NewResourceManager()
	lease, _, err := manager.Acquire(context.Background(), "pool", "resource", func(context.Context) (any, func(context.Context) error, error) {
		return "value", func(context.Context) error { return nil }, nil
	})
	if err != nil { t.Fatal(err) }
	if err := manager.Validate(); err != nil { t.Fatalf("valid manager: %v", err) }
	lease.entry.refs++
	if err := manager.Validate(); err == nil { t.Fatal("Validate accepted pool lease mismatch") }
	lease.entry.refs--
	if err := lease.Release(context.Background()); err != nil { t.Fatal(err) }
}


func TestResourceManagerRetryFailedCleanupsContinuesAndSorts(t *testing.T) {
	manager := NewResourceManager()
	var recoveredCalls atomic.Int32
	for _, item := range []struct {
		pool string
		key string
		cleanup func(context.Context) error
	}{
		{pool: "z-pool", key: "z-resource", cleanup: func(context.Context) error {
			if recoveredCalls.Add(1) == 1 { return errors.New("temporary failure") }
			return nil
		}},
		{pool: "a-pool", key: "a-resource", cleanup: func(context.Context) error {
			return errors.New("persistent failure")
		}},
	} {
		lease, _, err := manager.Acquire(context.Background(), item.pool, item.key, func(context.Context) (any, func(context.Context) error, error) {
			return item.key, item.cleanup, nil
		})
		if err != nil { t.Fatalf("Acquire %s/%s: %v", item.pool, item.key, err) }
		if err := lease.Release(context.Background()); err == nil { t.Fatalf("Release %s/%s: expected cleanup failure", item.pool, item.key) }
	}

	results, err := manager.RetryFailedCleanups(context.Background())
	if err == nil { t.Fatal("expected aggregate recovery error for persistent failure") }
	if len(results) != 2 { t.Fatalf("results = %+v, want two attempted resources", results) }
	if results[0].Pool != "a-pool" || results[0].Key != "a-resource" || results[0].Error == "" {
		t.Errorf("first result = %+v, want failed a-pool resource", results[0])
	}
	if results[1].Pool != "z-pool" || results[1].Key != "z-resource" || results[1].Error != "" {
		t.Errorf("second result = %+v, want recovered z-pool resource", results[1])
	}
	stats := manager.Stats()
	if stats.FailedCleanup != 1 || stats.Entries != 1 {
		t.Fatalf("stats after recovery = %+v, want one retained failed entry", stats)
	}
	if err := manager.RetryCleanup(context.Background(), "a-pool", "a-resource"); err == nil {
		t.Fatal("persistent cleanup failure unexpectedly recovered")
	}
}

// Cancellation during a recovery callback must stop the pass before later pools are retried.
func TestResourceManagerRetryFailedCleanupIgnoresStaleSnapshot(t *testing.T) {
	manager := NewResourceManager()
	var cleanupCalls atomic.Int32
	lease, _, err := manager.Acquire(context.Background(), "pool", "resource", func(context.Context) (any, func(context.Context) error, error) {
		return "old", func(context.Context) error {
			if cleanupCalls.Add(1) == 1 {
				return errors.New("initial cleanup failure")
			}
			return nil
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := lease.Release(context.Background()); err == nil {
		t.Fatal("expected initial cleanup failure")
	}
	pool, err := manager.Pool("pool")
	if err != nil {
		t.Fatal(err)
	}

	// Capture the exact failed entry as the manager would before a concurrent
	// recovery wins and the key is reused by a different resource.
	pool.mu.Lock()
	oldEntry := pool.entries["resource"]
	pool.mu.Unlock()
	if oldEntry == nil {
		t.Fatal("failed resource entry missing before snapshot")
	}
	if err := pool.RetryCleanup(context.Background(), "resource"); err != nil {
		t.Fatal(err)
	}

	var replacementCleanupCalls atomic.Int32
	newLease, _, err := pool.Acquire(context.Background(), "resource", func(context.Context) (any, func(context.Context) error, error) {
		return "new", func(context.Context) error {
			if replacementCleanupCalls.Add(1) == 1 {
				return errors.New("replacement cleanup failure")
			}
			return nil
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := newLease.Release(context.Background()); err == nil {
		t.Fatal("expected replacement cleanup failure")
	}
	if err := retryCleanupFromSnapshot(context.Background(), pool, "resource", oldEntry); err != nil {
		t.Fatalf("stale snapshot retry error = %v, want nil after old entry recovery", err)
	}
	if got := replacementCleanupCalls.Load(); got != 1 {
		t.Fatalf("replacement cleanup calls after stale retry = %d, want 1 (must not touch replacement)", got)
	}
	statuses := pool.ResourceStatuses()
	if len(statuses) != 1 || statuses[0].State != ResourcePoolEntryCleanupFailed {
		t.Fatalf("replacement status after stale retry = %+v, want cleanup_failed", statuses)
	}
	if err := pool.RetryCleanup(context.Background(), "resource"); err != nil {
		t.Fatalf("explicit replacement retry: %v", err)
	}
	if got := replacementCleanupCalls.Load(); got != 2 {
		t.Fatalf("replacement cleanup calls after explicit retry = %d, want 2", got)
	}
}
func TestResourceManagerRetryFailedCleanupSnapshotPreservesRealFailure(t *testing.T) {
	pool := NewResourcePool()
	lease, _, err := pool.Acquire(context.Background(), "resource", func(context.Context) (any, func(context.Context) error, error) {
		return "value", func(context.Context) error {
			return errors.New("persistent cleanup failure")
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := lease.Release(context.Background()); err == nil {
		t.Fatal("expected initial cleanup failure")
	}
	pool.mu.Lock()
	expected := pool.entries["resource"]
	pool.mu.Unlock()
	if expected == nil {
		t.Fatal("failed resource entry missing")
	}
	if err := retryCleanupFromSnapshot(context.Background(), pool, "resource", expected); err == nil || !strings.Contains(err.Error(), "persistent cleanup failure") {
		t.Fatalf("retry error = %v, want persistent cleanup failure", err)
	}
}
func TestResourceManagerRetryFailedCleanupsStopsAfterMidPassCancellation(t *testing.T) {
	manager := NewResourceManager()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var firstCalls, laterCalls atomic.Int32
	for _, item := range []struct {
		pool string
		cleanup func(context.Context) error
	}{
		{pool: "a-pool", cleanup: func(context.Context) error {
			if firstCalls.Add(1) == 1 {
				return errors.New("initial cleanup failure")
			}
			cancel()
			return nil
		}},
		{pool: "b-pool", cleanup: func(context.Context) error {
			laterCalls.Add(1)
			return errors.New("initial cleanup failure")
		}},
	} {
		lease, _, err := manager.Acquire(ctx, item.pool, "resource", func(context.Context) (any, func(context.Context) error, error) {
			return item.pool, item.cleanup, nil
		})
		if err != nil {
			t.Fatalf("Acquire %s: %v", item.pool, err)
		}
		if err := lease.Release(context.Background()); err == nil {
			t.Fatalf("Release %s: expected initial cleanup failure", item.pool)
		}
	}

	results, err := manager.RetryFailedCleanups(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("RetryFailedCleanups error = %v, want context.Canceled", err)
	}
	if len(results) != 1 || results[0].Pool != "a-pool" || results[0].Key != "resource" || results[0].Error != context.Canceled.Error() {
		t.Fatalf("recovery results = %+v, want the successful cleanup result to retain the observed cancellation", results)
	}
	if got := firstCalls.Load(); got != 2 {
		t.Fatalf("first cleanup calls = %d, want 2", got)
	}
	if got := laterCalls.Load(); got != 1 {
		t.Fatalf("later cleanup calls = %d, want 1 initial attempt and no recovery retry", got)
	}
	stats := manager.Stats()
	if stats.FailedCleanup != 1 || stats.Entries != 1 {
		t.Fatalf("stats after canceled recovery = %+v, want one unrecovered entry", stats)
	}
}

func TestResourceManagerRetryFailedCleanupsHonorsCanceledContext(t *testing.T) {
	manager := NewResourceManager()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	results, err := manager.RetryFailedCleanups(ctx)
	if !errors.Is(err, context.Canceled) { t.Fatalf("error = %v, want context.Canceled", err) }
	if len(results) != 0 { t.Fatalf("results = %+v, want none", results) }
}


func TestResourceLeaseEntryIdentityRejectsReusedKey(t *testing.T) {
	pool := NewResourcePool()
	var replacementCleanupCalls atomic.Int32
	original, _, err := pool.Acquire(context.Background(), "dependency", func(context.Context) (any, func(context.Context) error, error) {
		return "original", func(context.Context) error { return nil }, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := original.Release(context.Background()); err != nil {
		t.Fatal(err)
	}
	replacement, value, err := pool.Acquire(context.Background(), "dependency", func(context.Context) (any, func(context.Context) error, error) {
		return "replacement", func(context.Context) error {
			if replacementCleanupCalls.Add(1) == 1 {
				return errors.New("replacement cleanup failure")
			}
			return nil
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if value != "replacement" {
		t.Fatalf("replacement value = %v, want replacement", value)
	}
	if err := replacement.Release(context.Background()); err == nil {
		t.Fatal("replacement release should retain its failed cleanup")
	}
	if err := pool.retryCleanup(context.Background(), "dependency", original.entry); err != nil {
		t.Fatalf("retry through stale original lease = %v, want no-op", err)
	}
	if got := replacementCleanupCalls.Load(); got != 1 {
		t.Fatalf("replacement cleanup calls after stale retry = %d, want 1", got)
	}
	if stats := pool.Stats(); stats.Entries != 1 || stats.FailedCleanup != 1 {
		t.Fatalf("replacement state after stale retry = %+v, want failed replacement retained", stats)
	}
	if err := pool.RetryCleanup(context.Background(), "dependency"); err != nil {
		t.Fatalf("retrying current replacement: %v", err)
	}
	if got := replacementCleanupCalls.Load(); got != 2 {
		t.Fatalf("replacement cleanup calls after explicit retry = %d, want 2", got)
	}
}



func TestResourceManagerValidateChecksDependencyReservationState(t *testing.T) {
	node := resourceNode{pool: "app", key: "service"}

	t.Run("in-flight reservation is valid", func(t *testing.T) {
		manager := NewResourceManager()
		manager.dependencies[node] = make(map[resourceNode]struct{})
		manager.dependencyDeclared[node] = true
		manager.dependencyReservations[node] = 1
		if err := manager.Validate(); err != nil {
			t.Fatalf("Validate rejected an in-flight declaration: %v", err)
		}
	})

	for _, tc := range []struct {
		name string
		setup func(*ResourceManager)
		want string
	}{
		{
			name: "orphan reservation",
			setup: func(manager *ResourceManager) {
				manager.dependencyReservations[node] = 1
			},
			want: "has no declaration",
		},
		{
			name: "non-positive reservation",
			setup: func(manager *ResourceManager) {
				manager.dependencyDeclared[node] = true
				manager.dependencyReservations[node] = 0
			},
			want: "invalid count",
		},
		{
			name: "committed declaration missing",
			setup: func(manager *ResourceManager) {
				manager.dependencyCommitted[node] = true
			},
			want: "is missing",
		},
		{
			name: "unowned provisional declaration",
			setup: func(manager *ResourceManager) {
				manager.dependencies[node] = make(map[resourceNode]struct{})
				manager.dependencyDeclared[node] = true
			},
			want: "neither a committed owner nor an in-flight reservation",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manager := NewResourceManager()
			tc.setup(manager)
			err := manager.Validate()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Validate error = %v, want diagnostic containing %q", err, tc.want)
			}
		})
	}
}


func TestResourceManagerRetryFailedCleanupsRecoversPanicAndContinues(t *testing.T) {
	manager := NewResourceManager()
	var laterCleanupCalls atomic.Int32
	for _, item := range []struct {
		pool    string
		key     string
		cleanup func(context.Context) error
	}{
		{
			pool: "a-pool",
			key:  "panic-resource",
			cleanup: func(context.Context) error {
				panic("cleanup panic during manager recovery")
			},
		},
		{
			pool: "b-pool",
			key:  "later-resource",
			cleanup: func(context.Context) error {
				if laterCleanupCalls.Add(1) == 1 {
					return errors.New("initial cleanup failure for later resource")
				}
				return nil
			},
		},
	} {
		lease, _, err := manager.Acquire(context.Background(), item.pool, item.key, func(context.Context) (any, func(context.Context) error, error) {
			return item.key, item.cleanup, nil
		})
		if err != nil {
			t.Fatalf("Acquire %s/%s: %v", item.pool, item.key, err)
		}
		if err := lease.Release(context.Background()); err == nil {
			t.Fatalf("Release %s/%s: expected initial cleanup failure", item.pool, item.key)
		}
	}

	results, err := manager.RetryFailedCleanups(context.Background())
	if err == nil || !strings.Contains(err.Error(), "cleanup panic during manager recovery") {
		t.Fatalf("RetryFailedCleanups error = %v, want recovered panic", err)
	}
	if len(results) != 2 {
		t.Fatalf("RetryFailedCleanups results = %+v, want both resources attempted", results)
	}
	if results[0].Pool != "a-pool" || results[0].Error == "" {
		t.Fatalf("first result = %+v, want panic failure for a-pool", results[0])
	}
	if results[1].Pool != "b-pool" || results[1].Error != "" {
		t.Fatalf("second result = %+v, want successful recovery for b-pool", results[1])
	}
	if got := laterCleanupCalls.Load(); got != 2 {
		t.Fatalf("later cleanup calls = %d, want one initial failure and one recovery attempt", got)
	}

	var panicAudit, successAudit bool
	for _, event := range manager.AuditEvents(0) {
		if event.Action != "cleanup-retry" || event.Owner != "manager-recovery" {
			continue
		}
		if event.Pool == "a-pool" && strings.Contains(event.Error, "cleanup panic during manager recovery") {
			panicAudit = true
		}
		if event.Pool == "b-pool" && event.Error == "" {
			successAudit = true
		}
	}
	if !panicAudit || !successAudit {
		t.Fatalf("manager recovery audit missing panic/success outcomes: panic=%v success=%v events=%+v", panicAudit, successAudit, manager.AuditEvents(0))
	}
	stats := manager.Stats()
	if stats.FailedCleanup != 1 || stats.Entries != 1 {
		t.Fatalf("stats after panic recovery = %+v, want one retained failed entry", stats)
	}
}



func TestResourceManagerNestedDependencyRetryDoesNotRepeatAncestorCleanup(t *testing.T) {
	manager := NewResourceManager()
	var rootCalls, middleCalls, leafCalls atomic.Int32
	var order []string
	leafFactory := func(context.Context) (any, func(context.Context) error, error) {
		return "leaf", func(context.Context) error {
			order = append(order, "leaf")
			if leafCalls.Add(1) < 3 {
				return errors.New("leaf cleanup temporarily unavailable")
			}
			return nil
		}, nil
	}
	middleFactory := func(context.Context) (any, func(context.Context) error, error) {
		return "middle", func(context.Context) error {
			middleCalls.Add(1)
			order = append(order, "middle")
			return nil
		}, nil
	}
	middleLease, _, err := manager.AcquireWithDependencies(context.Background(), "services", "middle", "middle-owner", []ResourceDependency{
		{PoolName: "infra", Key: "leaf", Owner: "middle-owner", Factory: leafFactory},
	}, middleFactory)
	if err != nil {
		t.Fatalf("acquire middle with leaf dependency: %v", err)
	}
	rootLease, _, err := manager.AcquireWithDependencies(context.Background(), "services", "root", "root-owner", []ResourceDependency{
		{PoolName: "services", Key: "middle", Owner: "root-owner", Factory: middleFactory},
	}, func(context.Context) (any, func(context.Context) error, error) {
		return "root", func(context.Context) error {
			rootCalls.Add(1)
			order = append(order, "root")
			return nil
		}, nil
	})
	if err != nil {
		t.Fatalf("acquire root with middle dependency: %v", err)
	}
	if err := middleLease.Release(context.Background()); err != nil {
		t.Fatalf("release standalone middle lease while root retains it: %v", err)
	}

	if err := rootLease.Release(context.Background()); err == nil || !strings.Contains(err.Error(), "leaf cleanup temporarily unavailable") {
		t.Fatalf("root release error = %v, want leaf cleanup failure", err)
	}
	if rootCalls.Load() != 1 || middleCalls.Load() != 1 || leafCalls.Load() != 2 {
		t.Fatalf("cleanup calls after failed transitive release: root=%d middle=%d leaf=%d, want 1/1/2", rootCalls.Load(), middleCalls.Load(), leafCalls.Load())
	}
	if !reflect.DeepEqual(order, []string{"root", "middle", "leaf", "leaf"}) {
		t.Fatalf("cleanup order after failed transitive release = %v", order)
	}
	graph := manager.DependencyGraph()
	if len(graph.Edges) != 2 {
		t.Fatalf("dependency graph after leaf cleanup failure = %+v, want both ancestor edges retained", graph)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after leaf cleanup failure: %v", err)
	}

	if err := manager.RetryCleanup(context.Background(), "services", "root"); err != nil {
		t.Fatalf("retry root cleanup after leaf recovery: %v", err)
	}
	if rootCalls.Load() != 1 || middleCalls.Load() != 1 || leafCalls.Load() != 3 {
		t.Fatalf("cleanup calls after recovery: root=%d middle=%d leaf=%d, want 1/1/3 without repeating successful ancestors", rootCalls.Load(), middleCalls.Load(), leafCalls.Load())
	}
	if !reflect.DeepEqual(order, []string{"root", "middle", "leaf", "leaf", "leaf"}) {
		t.Fatalf("cleanup order after recovery = %v", order)
	}
	if stats := manager.Stats(); stats.Entries != 0 || stats.ActiveLeases != 0 || stats.FailedCleanup != 0 {
		t.Fatalf("manager stats after transitive recovery = %+v, want fully drained manager", stats)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after transitive recovery: %v", err)
	}
}

func TestResourceManagerDependencyCleanupPanicRetainsParentForRecovery(t *testing.T) {
	manager := NewResourceManager()
	var primaryCleanupCalls, dependencyCleanupCalls atomic.Int32
	lease, _, err := manager.AcquireWithDependencies(context.Background(), "app", "service", "owner", []ResourceDependency{
		{
			PoolName: "infra",
			Key:      "database",
			Owner:    "database-owner",
			Factory: func(context.Context) (any, func(context.Context) error, error) {
				return "database", func(context.Context) error {
					switch dependencyCleanupCalls.Add(1) {
					case 1:
						panic("dependency cleanup panic")
					case 2:
						panic("dependency cleanup retry panic")
					default:
						return nil
					}
				}, nil
			},
		},
	}, func(context.Context) (any, func(context.Context) error, error) {
		return "service", func(context.Context) error {
			primaryCleanupCalls.Add(1)
			return nil
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	err = lease.Release(context.Background())
	if err == nil || !strings.Contains(err.Error(), "dependency cleanup retry panic") {
		t.Fatalf("primary Release error = %v, want second dependency cleanup panic", err)
	}
	if got := primaryCleanupCalls.Load(); got != 1 {
		t.Fatalf("primary cleanup calls after failed dependency cleanup = %d, want 1", got)
	}
	if got := dependencyCleanupCalls.Load(); got != 2 {
		t.Fatalf("dependency cleanup calls after failed release/retry = %d, want 2", got)
	}
	if stats := manager.Stats(); stats.Entries != 2 || stats.FailedCleanup != 2 || stats.ActiveLeases != 0 {
		t.Fatalf("manager stats after dependency cleanup panic = %+v, want retained primary and dependency failures", stats)
	}
	graph := manager.DependencyGraph()
	if len(graph.Edges) != 1 || graph.Edges[0].From.Pool != "app" || graph.Edges[0].To.Pool != "infra" {
		t.Fatalf("dependency graph after failed cleanup = %+v, want parent edge retained", graph)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation with retained dependency cleanup: %v", err)
	}

	if err := manager.RetryCleanup(context.Background(), "app", "service"); err != nil {
		t.Fatalf("retry parent cleanup after dependency panic: %v", err)
	}
	if got := primaryCleanupCalls.Load(); got != 1 {
		t.Fatalf("primary cleanup calls after retry = %d, want no duplicate primary cleanup", got)
	}
	if got := dependencyCleanupCalls.Load(); got != 3 {
		t.Fatalf("dependency cleanup calls after retry = %d, want successful third attempt", got)
	}
	if stats := manager.Stats(); stats.Entries != 0 || stats.FailedCleanup != 0 || stats.ActiveLeases != 0 {
		t.Fatalf("manager stats after dependency recovery = %+v, want all resources drained", stats)
	}
	if graph := manager.DependencyGraph(); len(graph.Edges) != 1 || graph.Edges[0].From.Pool != "app" || graph.Edges[0].To.Pool != "infra" {
		t.Fatalf("dependency graph after recovery = %+v, want the committed declaration retained", graph)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after dependency recovery: %v", err)
	}
}


func TestResourceManagerConcurrentIdenticalDependencyAcquisitionsShareOwnership(t *testing.T) {
	manager := NewResourceManager()
	var dependencyFactories, dependencyCleanups atomic.Int32
	var primaryFactories, primaryCleanups atomic.Int32
	dependencyFactory := func(context.Context) (any, func(context.Context) error, error) {
		dependencyFactories.Add(1)
		return "database", func(context.Context) error {
			dependencyCleanups.Add(1)
			return nil
		}, nil
	}
	primaryEntered := make(chan struct{})
	allowPrimary := make(chan struct{})
	primaryFactory := func(context.Context) (any, func(context.Context) error, error) {
		primaryFactories.Add(1)
		close(primaryEntered)
		<-allowPrimary
		return "service", func(context.Context) error {
			primaryCleanups.Add(1)
			return nil
		}, nil
	}
	deps := []ResourceDependency{{PoolName: "infra", Key: "database", Factory: dependencyFactory}}
	type acquisition struct {
		lease *ResourceLease
		value any
		err error
	}
	results := make(chan acquisition, 2)
	for i := 0; i < 2; i++ {
		go func() {
			lease, value, err := manager.AcquireWithDependencies(context.Background(), "app", "service", "concurrent-owner", deps, primaryFactory)
			results <- acquisition{lease: lease, value: value, err: err}
		}()
	}
	select {
	case <-primaryEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("primary factory did not start")
	}

	dependencyPool, err := manager.Pool("infra")
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.After(5 * time.Second)
	for {
		dependencyPool.mu.Lock()
		entry := dependencyPool.entries["database"]
		refs := 0
		if entry != nil {
			refs = entry.refs
		}
		dependencyPool.mu.Unlock()
		if refs == 2 {
			break
		}
		select {
		case <-deadline:
			t.Fatalf("concurrent callers did not both acquire the shared dependency; refs=%d", refs)
		case <-time.After(time.Millisecond):
		}
	}
	close(allowPrimary)

	acquired := make([]acquisition, 0, 2)
	for i := 0; i < 2; i++ {
		select {
		case result := <-results:
			if result.err != nil {
				t.Fatalf("concurrent AcquireWithDependencies: %v", result.err)
			}
			if result.value != "service" || result.lease == nil {
				t.Fatalf("concurrent acquisition = value %v lease %v, want service lease", result.value, result.lease)
			}
			acquired = append(acquired, result)
		case <-time.After(5 * time.Second):
			t.Fatal("concurrent dependency acquisition did not finish")
		}
	}
	if got := dependencyFactories.Load(); got != 1 {
		t.Fatalf("dependency factory calls = %d, want 1", got)
	}
	if got := primaryFactories.Load(); got != 1 {
		t.Fatalf("primary factory calls = %d, want 1", got)
	}
	if stats := manager.Stats(); stats.Entries != 2 || stats.ActiveLeases != 3 {
		t.Fatalf("manager stats with two shared primary leases = %+v, want two entries and three leases", stats)
	}

	if err := acquired[0].lease.Release(context.Background()); err != nil {
		t.Fatalf("first primary release: %v", err)
	}
	if got := primaryCleanups.Load(); got != 0 {
		t.Fatalf("primary cleanup after first shared release = %d, want 0", got)
	}
	if got := dependencyCleanups.Load(); got != 0 {
		t.Fatalf("dependency cleanup after first shared release = %d, want 0", got)
	}
	if stats := manager.Stats(); stats.Entries != 2 || stats.ActiveLeases != 2 {
		t.Fatalf("manager stats after first primary release = %+v, want two remaining leases", stats)
	}

	if err := acquired[1].lease.Release(context.Background()); err != nil {
		t.Fatalf("final primary release: %v", err)
	}
	if got := primaryCleanups.Load(); got != 1 {
		t.Fatalf("primary cleanup calls = %d, want 1", got)
	}
	if got := dependencyCleanups.Load(); got != 1 {
		t.Fatalf("dependency cleanup calls = %d, want 1", got)
	}
	if stats := manager.Stats(); stats.Entries != 0 || stats.ActiveLeases != 0 || stats.FailedCleanup != 0 {
		t.Fatalf("manager stats after final release = %+v, want all resources drained", stats)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after concurrent releases: %v", err)
	}
}


func TestResourceManagerCloseRacingDependencyAcquisitionRollsBackInFlightResources(t *testing.T) {
	manager := NewResourceManager()
	var dependencyCleanupCalls, primaryCleanupCalls atomic.Int32
	dependencyFactory := func(context.Context) (any, func(context.Context) error, error) {
		return "database", func(context.Context) error {
			dependencyCleanupCalls.Add(1)
			return nil
		}, nil
	}
	primaryFactoryEntered := make(chan struct{})
	allowPrimaryFactory := make(chan struct{})
	acquireResult := make(chan error, 1)
	go func() {
		_, _, err := manager.AcquireWithDependencies(context.Background(), "app", "service", "owner", []ResourceDependency{
			{PoolName: "infra", Key: "database", Factory: dependencyFactory},
		}, func(context.Context) (any, func(context.Context) error, error) {
			close(primaryFactoryEntered)
			<-allowPrimaryFactory
			return "service", func(context.Context) error {
				primaryCleanupCalls.Add(1)
				return nil
			}, nil
		})
		acquireResult <- err
	}()
	select {
	case <-primaryFactoryEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("primary factory did not start")
	}

	closeResult := make(chan error, 1)
	go func() { closeResult <- manager.Close(context.Background()) }()
	deadline := time.After(5 * time.Second)
	var closeErr error
	closeReturned := false
	for !manager.Stats().Closed && !closeReturned {
		select {
		case closeErr = <-closeResult:
			closeReturned = true
			// Stats may have been sampled just before Close published the
			// transition. Recheck after observing the completion signal rather
			// than treating that polling race as an early-return violation.
			if !manager.Stats().Closed {
				t.Fatalf("manager Close returned before shutdown state was published: %v", closeErr)
			}
		case <-deadline:
			t.Fatal("manager Close did not publish closed state")
		case <-time.After(time.Millisecond):
		}
	}
	if !closeReturned {
		select {
		case closeErr = <-closeResult:
		case <-time.After(5 * time.Second):
			t.Fatal("manager Close did not finish while acquisition factory was blocked")
		}
	}
	if closeErr != nil {
		t.Fatalf("manager Close with an in-flight acquisition: %v", closeErr)
	}

	close(allowPrimaryFactory)
	select {
	case err := <-acquireResult:
		if !errors.Is(err, ErrResourcePoolClosed) {
			t.Fatalf("in-flight acquisition error = %v, want ErrResourcePoolClosed", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("in-flight acquisition did not roll back after pool shutdown")
	}
	if got := primaryCleanupCalls.Load(); got != 1 {
		t.Fatalf("primary rollback cleanup calls = %d, want 1", got)
	}
	if got := dependencyCleanupCalls.Load(); got != 1 {
		t.Fatalf("dependency cleanup calls = %d, want 1", got)
	}
	if stats := manager.Stats(); stats.Entries != 0 || stats.ActiveLeases != 0 || stats.Creating != 0 || stats.FailedCleanup != 0 {
		t.Fatalf("manager stats after close/acquire race = %+v, want fully rolled back", stats)
	}
	if graph := manager.DependencyGraph(); len(graph.Edges) != 0 {
		t.Fatalf("dependency graph after failed in-flight acquisition = %+v, want provisional declaration rolled back", graph)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after close/acquire race: %v", err)
	}
}


// Concurrent bulk recovery passes must not run the same failed cleanup twice.
func TestResourceManagerConcurrentBulkRecoveryDoesNotOverlap(t *testing.T) {
	manager := NewResourceManager()
	var cleanupCalls atomic.Int32
	retryEntered := make(chan struct{})
	allowRetry := make(chan struct{})
	lease, _, err := manager.Acquire(context.Background(), "workers", "shared", func(context.Context) (any, func(context.Context) error, error) {
		return "worker", func(context.Context) error {
			switch cleanupCalls.Add(1) {
			case 1:
				return errors.New("initial cleanup failure")
			case 2:
				close(retryEntered)
				<-allowRetry
				return nil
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
	go func() {
		_, err := manager.RetryFailedCleanups(context.Background())
		firstDone <- err
	}()
	select {
	case <-retryEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("first bulk recovery did not enter cleanup")
	}

	_, secondErr := manager.RetryFailedCleanups(context.Background())
	if !errors.Is(secondErr, ErrResourcePoolBusy) {
		t.Fatalf("second bulk recovery error = %v, want ErrResourcePoolBusy", secondErr)
	}
	if got := cleanupCalls.Load(); got != 2 {
		t.Fatalf("cleanup calls while first recovery is blocked = %d, want 2 without overlap", got)
	}

	close(allowRetry)
	select {
	case err := <-firstDone:
		if err != nil {
			t.Fatalf("first bulk recovery: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("first bulk recovery did not finish")
	}
	if got := cleanupCalls.Load(); got != 2 {
		t.Fatalf("cleanup calls after both recovery requests = %d, want 2", got)
	}
	if stats := manager.Stats(); stats.Entries != 0 || stats.FailedCleanup != 0 || stats.ActiveLeases != 0 {
		t.Fatalf("manager stats after concurrent recovery = %+v, want fully drained", stats)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after concurrent recovery: %v", err)
	}
}

// A bulk recovery waiting behind another pass must honor its own context.
func TestResourceManagerBulkRecoveryWaitCanBeCanceled(t *testing.T) {
	manager := NewResourceManager()
	var cleanupCalls atomic.Int32
	retryEntered := make(chan struct{})
	allowRetry := make(chan struct{})
	lease, _, err := manager.Acquire(context.Background(), "workers", "blocked", func(context.Context) (any, func(context.Context) error, error) {
		return "worker", func(context.Context) error {
			if cleanupCalls.Add(1) == 1 {
				return errors.New("initial cleanup failure")
			}
			close(retryEntered)
			<-allowRetry
			return nil
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := lease.Release(context.Background()); err == nil {
		t.Fatal("expected initial cleanup failure")
	}

	firstDone := make(chan error, 1)
	go func() {
		_, err := manager.RetryFailedCleanups(context.Background())
		firstDone <- err
	}()
	select {
	case <-retryEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("first bulk recovery did not enter cleanup")
	}

	waitCtx, cancel := context.WithCancel(context.Background())
	secondStarted := make(chan struct{})
	secondDone := make(chan error, 1)
	go func() {
		close(secondStarted)
		_, err := manager.RetryFailedCleanups(waitCtx)
		secondDone <- err
	}()
	<-secondStarted
	time.Sleep(25 * time.Millisecond)
	cancel()
	select {
	case err := <-secondDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("waiting bulk recovery error = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("waiting bulk recovery did not honor context cancellation")
	}
	if got := cleanupCalls.Load(); got != 2 {
		t.Fatalf("cleanup calls while second recovery was canceled = %d, want no overlapping retry", got)
	}

	close(allowRetry)
	select {
	case err := <-firstDone:
		if err != nil {
			t.Fatalf("first bulk recovery: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("first bulk recovery did not finish")
	}
	if got := cleanupCalls.Load(); got != 2 {
		t.Fatalf("cleanup calls after recovery = %d, want exactly 2", got)
	}
	if stats := manager.Stats(); stats.Entries != 0 || stats.FailedCleanup != 0 || stats.ActiveLeases != 0 {
		t.Fatalf("manager stats after recovery = %+v, want fully drained", stats)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after recovery: %v", err)
	}
}

// A targeted retry must not overlap a cleanup already owned by bulk recovery.
func TestResourceManagerTargetedRetryReportsBusyDuringBulkRecovery(t *testing.T) {
	manager := NewResourceManager()
	var cleanupCalls atomic.Int32
	retryEntered := make(chan struct{})
	allowRetry := make(chan struct{})
	lease, _, err := manager.Acquire(context.Background(), "workers", "targeted", func(context.Context) (any, func(context.Context) error, error) {
		return "worker", func(context.Context) error {
			switch cleanupCalls.Add(1) {
			case 1:
				return errors.New("initial cleanup failure")
			case 2:
				close(retryEntered)
				<-allowRetry
				return nil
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

	bulkDone := make(chan error, 1)
	go func() {
		_, err := manager.RetryFailedCleanups(context.Background())
		bulkDone <- err
	}()
	select {
	case <-retryEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("bulk recovery did not enter targeted resource cleanup")
	}

	err = manager.RetryCleanup(context.Background(), "workers", "targeted")
	if !errors.Is(err, ErrResourcePoolBusy) {
		t.Fatalf("targeted RetryCleanup during bulk recovery = %v, want ErrResourcePoolBusy", err)
	}
	if got := cleanupCalls.Load(); got != 2 {
		t.Fatalf("cleanup calls while bulk recovery owns the entry = %d, want no overlapping retry", got)
	}

	close(allowRetry)
	select {
	case err := <-bulkDone:
		if err != nil {
			t.Fatalf("bulk recovery: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("bulk recovery did not finish")
	}
	if got := cleanupCalls.Load(); got != 2 {
		t.Fatalf("cleanup calls after bulk recovery = %d, want exactly 2", got)
	}
	if stats := manager.Stats(); stats.Entries != 0 || stats.FailedCleanup != 0 || stats.ActiveLeases != 0 {
		t.Fatalf("manager stats after bulk recovery = %+v, want fully drained", stats)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after bulk recovery: %v", err)
	}
}

// Bulk recovery must not overlap a targeted retry that already owns an entry.
func TestResourceManagerBulkRecoveryReportsBusyDuringTargetedRetry(t *testing.T) {
	manager := NewResourceManager()
	var cleanupCalls atomic.Int32
	retryEntered := make(chan struct{})
	allowRetry := make(chan struct{})
	lease, _, err := manager.Acquire(context.Background(), "workers", "bulk", func(context.Context) (any, func(context.Context) error, error) {
		return "worker", func(context.Context) error {
			switch cleanupCalls.Add(1) {
			case 1:
				return errors.New("initial cleanup failure")
			case 2:
				close(retryEntered)
				<-allowRetry
				return nil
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

	targetedDone := make(chan error, 1)
	go func() {
		targetedDone <- manager.RetryCleanup(context.Background(), "workers", "bulk")
	}()
	select {
	case <-retryEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("targeted retry did not enter cleanup")
	}

	results, err := manager.RetryFailedCleanups(context.Background())
	if !errors.Is(err, ErrResourcePoolBusy) {
		t.Fatalf("bulk recovery during targeted retry = %v, want ErrResourcePoolBusy", err)
	}
	if len(results) != 1 || results[0].Pool != "workers" || results[0].Key != "bulk" ||
		!strings.Contains(results[0].Error, ErrResourcePoolBusy.Error()) {
		t.Fatalf("bulk recovery results = %+v, want busy result for the in-flight entry", results)
	}
	if got := cleanupCalls.Load(); got != 2 {
		t.Fatalf("cleanup calls while targeted retry owns the entry = %d, want no overlapping retry", got)
	}

	close(allowRetry)
	select {
	case err := <-targetedDone:
		if err != nil {
			t.Fatalf("targeted retry: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("targeted retry did not finish")
	}
	if got := cleanupCalls.Load(); got != 2 {
		t.Fatalf("cleanup calls after targeted retry = %d, want exactly 2", got)
	}
	if stats := manager.Stats(); stats.Entries != 0 || stats.FailedCleanup != 0 || stats.ActiveLeases != 0 {
		t.Fatalf("manager stats after targeted retry = %+v, want fully drained", stats)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after targeted retry: %v", err)
	}
}

// Canceling a targeted cleanup retry must preserve the failed entry for a later pass.
// A panic in a targeted cleanup retry must be converted to a failure and remain retryable.
func TestResourceManagerTargetedRetryPanicPreservesFailure(t *testing.T) {
	manager := NewResourceManager()
	var cleanupCalls atomic.Int32
	lease, _, err := manager.Acquire(context.Background(), "workers", "panic-targeted", func(context.Context) (any, func(context.Context) error, error) {
		return "worker", func(context.Context) error {
			switch cleanupCalls.Add(1) {
			case 1:
				return errors.New("initial cleanup failure")
			case 2:
				panic("targeted cleanup retry panic")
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

	err = manager.RetryCleanup(context.Background(), "workers", "panic-targeted")
	if err == nil || !strings.Contains(err.Error(), "targeted cleanup retry panic") {
		t.Fatalf("targeted retry error = %v, want recovered cleanup panic", err)
	}
	if got := cleanupCalls.Load(); got != 2 {
		t.Fatalf("cleanup calls after panic = %d, want 2", got)
	}
	if stats := manager.Stats(); stats.Entries != 1 || stats.FailedCleanup != 1 || stats.ActiveLeases != 0 {
		t.Fatalf("manager stats after panic = %+v, want failed entry retained", stats)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after targeted retry panic: %v", err)
	}

	if err := manager.RetryCleanup(context.Background(), "workers", "panic-targeted"); err != nil {
		t.Fatalf("retry after recovered panic: %v", err)
	}
	if got := cleanupCalls.Load(); got != 3 {
		t.Fatalf("cleanup calls after recovery = %d, want 3", got)
	}
	if stats := manager.Stats(); stats.Entries != 0 || stats.FailedCleanup != 0 || stats.ActiveLeases != 0 {
		t.Fatalf("manager stats after recovery = %+v, want fully drained", stats)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after recovery: %v", err)
	}
}

func TestResourceManagerTargetedRetryCancellationPreservesFailure(t *testing.T) {
	manager := NewResourceManager()
	var cleanupCalls atomic.Int32
	retryEntered := make(chan struct{})
	lease, _, err := manager.Acquire(context.Background(), "workers", "cancel-targeted", func(context.Context) (any, func(context.Context) error, error) {
		return "worker", func(ctx context.Context) error {
			switch cleanupCalls.Add(1) {
			case 1:
				return errors.New("initial cleanup failure")
			case 2:
				close(retryEntered)
				<-ctx.Done()
				return ctx.Err()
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

	ctx, cancel := context.WithCancel(context.Background())
	retryDone := make(chan error, 1)
	go func() {
		retryDone <- manager.RetryCleanup(ctx, "workers", "cancel-targeted")
	}()
	select {
	case <-retryEntered:
	case <-time.After(5 * time.Second):
		cancel()
		t.Fatal("targeted retry did not enter cleanup")
	}
	cancel()
	select {
	case err := <-retryDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("targeted retry error = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("targeted retry did not return after context cancellation")
	}
	if stats := manager.Stats(); stats.Entries != 1 || stats.FailedCleanup != 1 || stats.ActiveLeases != 0 {
		t.Fatalf("manager stats after canceled retry = %+v, want failed entry retained", stats)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after canceled retry: %v", err)
	}

	if err := manager.RetryCleanup(context.Background(), "workers", "cancel-targeted"); err != nil {
		t.Fatalf("retry after cancellation: %v", err)
	}
	if got := cleanupCalls.Load(); got != 3 {
		t.Fatalf("cleanup calls after recovery = %d, want initial attempt, canceled retry, and final retry", got)
	}
	if stats := manager.Stats(); stats.Entries != 0 || stats.FailedCleanup != 0 || stats.ActiveLeases != 0 {
		t.Fatalf("manager stats after final recovery = %+v, want fully drained", stats)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after final recovery: %v", err)
	}
}

// Manager Close must not overlap a targeted retry that already owns a failed entry.
// Close must be able to recover a failed entry after its targeted retry is canceled.
// Canceling the active Close cleanup must retain failed entries for a later Close.
func TestResourceManagerCloseCancellationPreservesFailedCleanup(t *testing.T) {
	manager := NewResourceManager()
	var cleanupCalls atomic.Int32
	closeRetryEntered := make(chan struct{})
	lease, _, err := manager.Acquire(context.Background(), "workers", "close-cancel", func(context.Context) (any, func(context.Context) error, error) {
		return "worker", func(ctx context.Context) error {
			switch cleanupCalls.Add(1) {
			case 1:
				return errors.New("initial cleanup failure")
			case 2:
				close(closeRetryEntered)
				<-ctx.Done()
				return ctx.Err()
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

	ctx, cancel := context.WithCancel(context.Background())
	closeDone := make(chan error, 1)
	go func() {
		closeDone <- manager.Close(ctx)
	}()
	select {
	case <-closeRetryEntered:
	case <-time.After(5 * time.Second):
		cancel()
		t.Fatal("Close did not enter failed cleanup retry")
	}
	cancel()
	select {
	case err := <-closeDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Close error = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Close did not return after context cancellation")
	}
	if stats := manager.Stats(); stats.Entries != 1 || stats.FailedCleanup != 1 || stats.ActiveLeases != 0 {
		t.Fatalf("manager stats after canceled Close = %+v, want failed entry retained", stats)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after canceled Close: %v", err)
	}

	if err := manager.Close(context.Background()); err != nil {
		t.Fatalf("second Close should recover canceled cleanup: %v", err)
	}
	if got := cleanupCalls.Load(); got != 3 {
		t.Fatalf("cleanup calls after Close recovery = %d, want 3", got)
	}
	if stats := manager.Stats(); stats.Entries != 0 || stats.FailedCleanup != 0 || stats.ActiveLeases != 0 || !stats.Closed {
		t.Fatalf("manager stats after Close recovery = %+v, want closed and fully drained", stats)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after Close recovery: %v", err)
	}
}

func TestResourceManagerCloseRecoversAfterTargetedRetryCancellation(t *testing.T) {
	manager := NewResourceManager()
	var cleanupCalls atomic.Int32
	retryEntered := make(chan struct{})
	lease, _, err := manager.Acquire(context.Background(), "workers", "cancel-close", func(context.Context) (any, func(context.Context) error, error) {
		return "worker", func(ctx context.Context) error {
			switch cleanupCalls.Add(1) {
			case 1:
				return errors.New("initial cleanup failure")
			case 2:
				close(retryEntered)
				<-ctx.Done()
				return ctx.Err()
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

	ctx, cancel := context.WithCancel(context.Background())
	retryDone := make(chan error, 1)
	go func() {
		retryDone <- manager.RetryCleanup(ctx, "workers", "cancel-close")
	}()
	select {
	case <-retryEntered:
	case <-time.After(5 * time.Second):
		cancel()
		t.Fatal("targeted retry did not enter cleanup")
	}
	cancel()
	select {
	case err := <-retryDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("targeted retry error = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("targeted retry did not return after cancellation")
	}

	if err := manager.Close(context.Background()); err != nil {
		t.Fatalf("manager Close should recover canceled targeted retry: %v", err)
	}
	if got := cleanupCalls.Load(); got != 3 {
		t.Fatalf("cleanup calls after Close recovery = %d, want 3", got)
	}
	if stats := manager.Stats(); stats.Entries != 0 || stats.FailedCleanup != 0 || stats.ActiveLeases != 0 || !stats.Closed {
		t.Fatalf("manager stats after Close recovery = %+v, want closed and fully drained", stats)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after Close recovery: %v", err)
	}
}

func TestResourceManagerCloseReportsBusyDuringTargetedRetry(t *testing.T) {
	manager := NewResourceManager()
	var cleanupCalls atomic.Int32
	retryEntered := make(chan struct{})
	allowRetry := make(chan struct{})
	lease, _, err := manager.Acquire(context.Background(), "workers", "targeted-close", func(context.Context) (any, func(context.Context) error, error) {
		return "worker", func(context.Context) error {
			switch cleanupCalls.Add(1) {
			case 1:
				return errors.New("initial cleanup failure")
			case 2:
				close(retryEntered)
				<-allowRetry
				return nil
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

	retryDone := make(chan error, 1)
	go func() {
		retryDone <- manager.RetryCleanup(context.Background(), "workers", "targeted-close")
	}()
	select {
	case <-retryEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("targeted retry did not enter cleanup")
	}

	if err := manager.Close(context.Background()); !errors.Is(err, ErrResourcePoolBusy) {
		t.Fatalf("manager Close during targeted retry = %v, want ErrResourcePoolBusy", err)
	}
	if got := cleanupCalls.Load(); got != 2 {
		t.Fatalf("cleanup calls while targeted retry is blocked = %d, want 2 without overlap", got)
	}

	close(allowRetry)
	select {
	case err := <-retryDone:
		if err != nil {
			t.Fatalf("targeted retry: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("targeted retry did not finish")
	}
	if err := manager.Close(context.Background()); err != nil {
		t.Fatalf("manager Close after targeted retry: %v", err)
	}
	if got := cleanupCalls.Load(); got != 2 {
		t.Fatalf("cleanup calls after Close = %d, want exactly 2", got)
	}
	if stats := manager.Stats(); stats.Entries != 0 || stats.FailedCleanup != 0 || stats.ActiveLeases != 0 || !stats.Closed {
		t.Fatalf("manager stats after targeted retry/Close = %+v, want closed and fully drained", stats)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after targeted retry/Close: %v", err)
	}
}

func TestResourceManagerCloseReportsBusyDuringManagerRecovery(t *testing.T) {
	manager := NewResourceManager()
	var cleanupCalls atomic.Int32
	retryCleanupEntered := make(chan struct{})
	allowRetryCleanup := make(chan struct{})
	lease, _, err := manager.Acquire(context.Background(), "workers", "retry-close", func(context.Context) (any, func(context.Context) error, error) {
		return "worker", func(context.Context) error {
			switch cleanupCalls.Add(1) {
			case 1:
				return errors.New("initial cleanup failure")
			case 2:
				close(retryCleanupEntered)
				<-allowRetryCleanup
				return nil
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

	recoveryDone := make(chan error, 1)
	go func() {
		_, err := manager.RetryFailedCleanups(context.Background())
		recoveryDone <- err
	}()
	select {
	case <-retryCleanupEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("manager recovery did not enter the retry cleanup")
	}

	closeErr := manager.Close(context.Background())
	if !errors.Is(closeErr, ErrResourcePoolBusy) {
		t.Fatalf("manager Close during active recovery = %v, want ErrResourcePoolBusy", closeErr)
	}
	if got := cleanupCalls.Load(); got != 2 {
		t.Fatalf("cleanup calls while recovery is blocked = %d, want 2 without overlap", got)
	}

	close(allowRetryCleanup)
	select {
	case err := <-recoveryDone:
		if err != nil {
			t.Fatalf("manager recovery: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("manager recovery did not finish")
	}
	if err := manager.Close(context.Background()); err != nil {
		t.Fatalf("manager Close after recovery completed: %v", err)
	}
	if got := cleanupCalls.Load(); got != 2 {
		t.Fatalf("cleanup calls after final Close = %d, want 2", got)
	}
	stats := manager.Stats()
	if stats.Entries != 0 || stats.FailedCleanup != 0 || !stats.Closed {
		t.Fatalf("manager state after recovery/Close handoff = %+v, want closed and fully drained", stats)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after recovery/Close handoff: %v", err)
	}
}


func TestResourceManagerBulkRecoveryDoesNotRetryReusedKeySnapshot(t *testing.T) {
	manager := NewResourceManager()
	var firstKeyCalls atomic.Int32
	firstEntered := make(chan struct{})
	allowFirstRetry := make(chan struct{})
	firstLease, _, err := manager.Acquire(context.Background(), "pool", "a-first", func(context.Context) (any, func(context.Context) error, error) {
		return "first", func(context.Context) error {
			if firstKeyCalls.Add(1) == 1 {
				return errors.New("initial first cleanup failure")
			}
			close(firstEntered)
			<-allowFirstRetry
			return nil
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var oldKeyCalls atomic.Int32
	oldLease, _, err := manager.Acquire(context.Background(), "pool", "b-reused", func(context.Context) (any, func(context.Context) error, error) {
		return "old", func(context.Context) error {
			if oldKeyCalls.Add(1) == 1 {
				return errors.New("initial old cleanup failure")
			}
			return nil
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := firstLease.Release(context.Background()); err == nil {
		t.Fatal("expected initial first cleanup failure")
	}
	if err := oldLease.Release(context.Background()); err == nil {
		t.Fatal("expected initial old-key cleanup failure")
	}

	recoveryDone := make(chan struct {
		results []ResourceCleanupRetryResult
		err error
	}, 1)
	go func() {
		results, err := manager.RetryFailedCleanups(context.Background())
		recoveryDone <- struct {
			results []ResourceCleanupRetryResult
			err error
		}{results: results, err: err}
	}()
	select {
	case <-firstEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("bulk recovery did not begin with the first sorted key")
	}

	pool, err := manager.Pool("pool")
	if err != nil {
		t.Fatal(err)
	}
	if err := pool.RetryCleanup(context.Background(), "b-reused"); err != nil {
		t.Fatalf("recover old b-reused entry: %v", err)
	}
	var replacementCalls atomic.Int32
	replacement, _, err := manager.Acquire(context.Background(), "pool", "b-reused", func(context.Context) (any, func(context.Context) error, error) {
		return "replacement", func(context.Context) error {
			if replacementCalls.Add(1) == 1 {
				return errors.New("replacement cleanup failure")
			}
			return nil
		}, nil
	})
	if err != nil {
		t.Fatalf("acquire replacement under reused key: %v", err)
	}
	if err := replacement.Release(context.Background()); err == nil {
		t.Fatal("expected replacement cleanup failure")
	}

	close(allowFirstRetry)
	var recovery struct {
		results []ResourceCleanupRetryResult
		err error
	}
	select {
	case recovery = <-recoveryDone:
	case <-time.After(5 * time.Second):
		t.Fatal("bulk recovery did not finish")
	}
	if recovery.err != nil {
		t.Fatalf("bulk recovery with a stale snapshot: %v", recovery.err)
	}
	if len(recovery.results) != 2 || recovery.results[0].Key != "a-first" || recovery.results[1].Key != "b-reused" {
		t.Fatalf("bulk recovery results = %+v, want sorted snapshots for both original entries", recovery.results)
	}
	if got := oldKeyCalls.Load(); got != 2 {
		t.Fatalf("old entry cleanup calls = %d, want initial failure plus one explicit recovery", got)
	}
	if got := replacementCalls.Load(); got != 1 {
		t.Fatalf("replacement cleanup calls after stale bulk snapshot = %d, want only its initial failure", got)
	}
	if statuses := pool.ResourceStatuses(); len(statuses) != 1 || statuses[0].Key != "b-reused" || statuses[0].Failure != "replacement cleanup failure" {
		t.Fatalf("replacement state after stale bulk snapshot = %+v, want replacement retained as failed", statuses)
	}
	if err := manager.RetryCleanup(context.Background(), "pool", "b-reused"); err != nil {
		t.Fatalf("explicit replacement recovery: %v", err)
	}
	if got := replacementCalls.Load(); got != 2 {
		t.Fatalf("replacement cleanup calls after explicit recovery = %d, want 2", got)
	}
	if stats := manager.Stats(); stats.Entries != 0 || stats.FailedCleanup != 0 {
		t.Fatalf("manager state after explicit recovery = %+v, want drained", stats)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after stale-snapshot recovery: %v", err)
	}
}


func TestResourceManagerRetryFailedCleanupsPreservesFailureAndCancellation(t *testing.T) {
	manager := NewResourceManager()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cleanupFailure := errors.New("recovery cleanup failed while canceling")
	var firstCalls, laterCalls atomic.Int32
	for _, item := range []struct {
		key string
		cleanup func(context.Context) error
	}{
		{key: "a-first", cleanup: func(context.Context) error {
			switch firstCalls.Add(1) {
			case 1:
				return errors.New("initial first cleanup failure")
			default:
				cancel()
				return cleanupFailure
			}
		}},
		{key: "b-later", cleanup: func(context.Context) error {
			laterCalls.Add(1)
			return errors.New("persistent later cleanup failure")
		}},
	} {
		lease, _, err := manager.Acquire(context.Background(), "shared-pool", item.key, func(context.Context) (any, func(context.Context) error, error) {
			return item.key, item.cleanup, nil
		})
		if err != nil {
			t.Fatalf("Acquire %s: %v", item.key, err)
		}
		if err := lease.Release(context.Background()); err == nil {
			t.Fatalf("Release %s: expected initial cleanup failure", item.key)
		}
	}

	results, err := manager.RetryFailedCleanups(ctx)
	if !errors.Is(err, cleanupFailure) || !errors.Is(err, context.Canceled) {
		t.Fatalf("RetryFailedCleanups error = %v, want cleanup failure and context.Canceled", err)
	}
	if len(results) != 1 || results[0].Pool != "shared-pool" || results[0].Key != "a-first" ||
		!strings.Contains(results[0].Error, cleanupFailure.Error()) ||
		!strings.Contains(results[0].Error, context.Canceled.Error()) {
		t.Fatalf("recovery results = %+v, want first-key result to preserve both errors", results)
	}
	if got := firstCalls.Load(); got != 2 {
		t.Fatalf("first cleanup calls = %d, want initial failure plus one recovery", got)
	}
	if got := laterCalls.Load(); got != 1 {
		t.Fatalf("later cleanup calls = %d, want only initial failure and no recovery attempt", got)
	}
	pool, err := manager.Pool("shared-pool")
	if err != nil {
		t.Fatal(err)
	}
	statuses := pool.ResourceStatuses()
	if len(statuses) != 2 || statuses[0].Key != "a-first" || statuses[0].State != ResourcePoolEntryCleanupFailed ||
		statuses[1].Key != "b-later" || statuses[1].State != ResourcePoolEntryCleanupFailed {
		t.Fatalf("remaining resource statuses = %+v, want both cleanup failures retained", statuses)
	}
	if stats := manager.Stats(); stats.Entries != 2 || stats.FailedCleanup != 2 {
		t.Fatalf("manager stats after combined failure and cancellation = %+v, want two failed entries", stats)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after combined failure and cancellation: %v", err)
	}
}

func TestResourceManagerRetryFailedCleanupsStopsWithinPoolAfterCancellation(t *testing.T) {
	manager := NewResourceManager()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var firstCalls, laterCalls atomic.Int32
	for _, item := range []struct {
		key string
		cleanup func(context.Context) error
	}{
		{key: "a-first", cleanup: func(context.Context) error {
			if firstCalls.Add(1) == 1 {
				return errors.New("initial first cleanup failure")
			}
			cancel()
			return nil
		}},
		{key: "b-later", cleanup: func(context.Context) error {
			laterCalls.Add(1)
			return errors.New("persistent later cleanup failure")
		}},
	} {
		lease, _, err := manager.Acquire(context.Background(), "shared-pool", item.key, func(context.Context) (any, func(context.Context) error, error) {
			return item.key, item.cleanup, nil
		})
		if err != nil {
			t.Fatalf("Acquire %s: %v", item.key, err)
		}
		if err := lease.Release(context.Background()); err == nil {
			t.Fatalf("Release %s: expected initial cleanup failure", item.key)
		}
	}

	results, err := manager.RetryFailedCleanups(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("RetryFailedCleanups error = %v, want context.Canceled", err)
	}
	if len(results) != 1 || results[0].Pool != "shared-pool" || results[0].Key != "a-first" || results[0].Error != context.Canceled.Error() {
		t.Fatalf("recovery results = %+v, want first-key result to report cancellation observed after cleanup", results)
	}
	if got := firstCalls.Load(); got != 2 {
		t.Fatalf("first cleanup calls = %d, want initial failure plus one recovery", got)
	}
	if got := laterCalls.Load(); got != 1 {
		t.Fatalf("later cleanup calls = %d, want only initial failure and no recovery attempt", got)
	}
	pool, err := manager.Pool("shared-pool")
	if err != nil {
		t.Fatal(err)
	}
	statuses := pool.ResourceStatuses()
	if len(statuses) != 1 || statuses[0].Key != "b-later" || statuses[0].State != ResourcePoolEntryCleanupFailed {
		t.Fatalf("remaining resource statuses = %+v, want only b-later cleanup_failed", statuses)
	}
	if stats := manager.Stats(); stats.Entries != 1 || stats.FailedCleanup != 1 {
		t.Fatalf("manager stats after canceled same-pool recovery = %+v, want one failed entry", stats)
	}
	if err := manager.Validate(); err != nil {
		t.Fatalf("manager validation after canceled same-pool recovery: %v", err)
	}
}


func TestResourceManagerRetryFailedCleanupsSkipsNilPoolAndContinues(t *testing.T) {
	manager := NewResourceManager()
	pool, err := manager.Pool("b-valid")
	if err != nil { t.Fatal(err) }
	var cleanupCalls atomic.Int32
	lease, _, err := manager.Acquire(context.Background(), "b-valid", "recoverable", func(context.Context) (any, func(context.Context) error, error) {
		return "value", func(context.Context) error {
			if cleanupCalls.Add(1) == 1 { return errors.New("initial cleanup failure") }
			return nil
		}, nil
	})
	if err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); err == nil { t.Fatal("Release error = nil, want initial cleanup failure") }
	// A nil pool is invalid manager state, but recovery must report it rather than panic or skip later valid pools.
	manager.mu.Lock()
	manager.pools["a-nil"] = nil
	manager.mu.Unlock()
	results, err := manager.RetryFailedCleanups(context.Background())
	if err == nil || !strings.Contains(err.Error(), "resource pool \"a-nil\" is nil") { t.Fatalf("RetryFailedCleanups error = %v, want nil-pool diagnostic", err) }
	if len(results) != 2 || results[0].Pool != "a-nil" || !strings.Contains(results[0].Error, "is nil") || results[1].Pool != "b-valid" || results[1].Key != "recoverable" || results[1].Error != "" {
		t.Fatalf("recovery results = %+v, want nil-pool diagnostic followed by successful valid-pool recovery", results)
	}
	if got := cleanupCalls.Load(); got != 2 { t.Fatalf("cleanup calls = %d, want initial failure plus one successful recovery", got) }
	if statuses := pool.ResourceStatuses(); len(statuses) != 0 { t.Fatalf("valid pool statuses after recovery = %+v, want empty", statuses) }
	manager.mu.Lock()
	delete(manager.pools, "a-nil")
	manager.mu.Unlock()
	if err := manager.Validate(); err != nil { t.Fatalf("manager validation after removing injected corruption: %v", err) }
}


func TestResourceManagerNilPoolDiagnosticsAndClose(t *testing.T) {
	manager := NewResourceManager()
	pool, err := manager.Pool("b-valid")
	if err != nil {
		t.Fatal(err)
	}
	var cleanupCalls atomic.Int32
	pool.mu.Lock()
	pool.entries["resource"] = &resourcePoolEntry{
		key: "resource",
		value: "value",
		cleanup: func(context.Context) error {
			cleanupCalls.Add(1)
			return nil
		},
		leases: make(map[uint64]resourceLeaseInfo),
		changed: make(chan struct{}),
	}
	pool.mu.Unlock()
	manager.mu.Lock()
	manager.pools["a-nil"] = nil
	manager.mu.Unlock()
	stats := manager.Stats()
	if stats.Pools != 2 || stats.Entries != 1 || stats.Closed {
		t.Fatalf("Stats with nil pool = %+v, want two registered pools, one entry and open manager", stats)
	}
	if leaks := manager.Leaks(0); len(leaks) != 0 {
		t.Fatalf("Leaks with idle valid-pool resource = %+v, want no outstanding leases", leaks)
	}
	err = manager.Close(context.Background())
	if err == nil || !strings.Contains(err.Error(), "resource pool \"a-nil\" is nil") {
		t.Fatalf("Close error = %v, want nil-pool diagnostic", err)
	}
	if got := cleanupCalls.Load(); got != 1 {
		t.Fatalf("valid pool cleanup calls = %d, want 1 despite another nil pool", got)
	}
	if stats := manager.Stats(); !stats.Closed || stats.Entries != 0 || stats.FailedCleanup != 0 {
		t.Fatalf("manager stats after partial-corruption Close = %+v, want closed and valid pool drained", stats)
	}
	if err := manager.Validate(); err == nil || !strings.Contains(err.Error(), `managed pool "a-nil" is nil`) {
		t.Fatalf("Validate error = %v, want nil-pool invariant diagnostic", err)
	}
}


func TestResourceManagerRetryFailedCleanupsReportsCorruptEntriesAndContinues(t *testing.T) {
	manager := NewResourceManager()
	pool, err := manager.Pool("pool")
	if err != nil { t.Fatal(err) }

	var cleanupCalls atomic.Int32
	lease, _, err := pool.Acquire(context.Background(), "z-valid", func(context.Context) (any, func(context.Context) error, error) {
		return "value", func(context.Context) error {
			if cleanupCalls.Add(1) == 1 { return errors.New("initial cleanup failure") }
			return nil
		}, nil
	})
	if err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); err == nil { t.Fatal("Release error = nil, want initial cleanup failure") }

	pool.mu.Lock()
	pool.entries["a-nil"] = nil
	pool.entries["b-relocated"] = &resourcePoolEntry{
		key: "actual-key", failed: errors.New("cleanup failed"),
		cleanup: func(context.Context) error { t.Fatal("corrupt entry cleanup must not run"); return nil },
		leases: make(map[uint64]resourceLeaseInfo),
	}
	pool.mu.Unlock()

	results, err := manager.RetryFailedCleanups(context.Background())
	if err == nil || !strings.Contains(err.Error(), `resource "a-nil" has a nil entry`) ||
		!strings.Contains(err.Error(), `resource map key "b-relocated" does not match entry key "actual-key"`) {
		t.Fatalf("RetryFailedCleanups error = %v, want both deterministic corruption diagnostics", err)
	}
	if len(results) != 3 ||
		results[0].Key != "a-nil" || !strings.Contains(results[0].Error, "nil entry") ||
		results[1].Key != "b-relocated" || !strings.Contains(results[1].Error, "does not match entry key") ||
		results[2].Key != "z-valid" || results[2].Error != "" {
		t.Fatalf("recovery results = %+v, want sorted corruption reports followed by successful recovery", results)
	}
	if got := cleanupCalls.Load(); got != 2 {
		t.Fatalf("valid cleanup calls = %d, want initial failure plus one successful retry", got)
	}
	events := manager.AuditEvents(0)
	var recoveryEvents []ResourceAuditEvent
	for _, event := range events {
		if event.Action == "cleanup-retry" && event.Owner == "manager-recovery" { recoveryEvents = append(recoveryEvents, event) }
	}
	if len(recoveryEvents) != 3 || recoveryEvents[0].Key != "a-nil" || recoveryEvents[1].Key != "b-relocated" || recoveryEvents[2].Key != "z-valid" {
		t.Fatalf("recovery audit events = %+v, want deterministic per-entry audit", recoveryEvents)
	}
}


func TestResourceManagerRecoveryCorruptionSnapshotIgnoresConcurrentRepair(t *testing.T) {
	pool := NewResourcePool()
	mismatched := &resourcePoolEntry{key: "old-key", leases: make(map[uint64]resourceLeaseInfo)}
	pool.mu.Lock()
	pool.entries["relocated"] = mismatched
	pool.entries["nil-entry"] = nil
	pool.mu.Unlock()

	if err := resourceRecoverySnapshotError(pool, "relocated", mismatched); err == nil ||
		!strings.Contains(err.Error(), `resource map key "relocated" does not match entry key "old-key"`) {
		t.Fatalf("mismatched snapshot error = %v, want deterministic identity diagnostic", err)
	}
	if err := resourceRecoverySnapshotError(pool, "nil-entry", nil); err == nil ||
		!strings.Contains(err.Error(), `resource "nil-entry" has a nil entry`) {
		t.Fatalf("nil snapshot error = %v, want deterministic nil-entry diagnostic", err)
	}

	// Repair both map slots after snapshot capture. The old diagnostics must
	// not be reported against a healthy replacement or a removed entry.
	pool.mu.Lock()
	delete(pool.entries, "nil-entry")
	pool.entries["relocated"] = &resourcePoolEntry{key: "relocated", leases: make(map[uint64]resourceLeaseInfo)}
	pool.mu.Unlock()
	if err := resourceRecoverySnapshotError(pool, "relocated", mismatched); err != nil {
		t.Fatalf("repaired mismatched snapshot error = %v, want stale snapshot ignored", err)
	}
	if err := resourceRecoverySnapshotError(pool, "nil-entry", nil); err != nil {
		t.Fatalf("removed nil snapshot error = %v, want stale snapshot ignored", err)
	}
}


func TestResourceManagerStatsAggregateInvalidEntries(t *testing.T) {
	manager := NewResourceManager()
	pool, err := manager.Pool("diagnostics")
	if err != nil { t.Fatal(err) }
	pool.mu.Lock()
	pool.entries["nil-entry"] = nil
	pool.entries["relocated"] = &resourcePoolEntry{key: "actual-key", leases: make(map[uint64]resourceLeaseInfo)}
	pool.mu.Unlock()

	stats := manager.Stats()
	if stats.Pools != 1 || stats.Entries != 2 || stats.InvalidEntries != 2 {
		t.Fatalf("manager stats = %+v, want one pool, two entries and two invalid entries", stats)
	}
}
