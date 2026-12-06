package runtime

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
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
	if len(leaks[0].Leases) != 1 || leaks[0].Leases[0].Owner != "evaluation-session" {
		t.Fatalf("unexpected lease owner: %+v", leaks[0].Leases)
	}
	if err := session.Close(context.Background()); err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); err != nil { t.Fatal(err) }
	if got := manager.Leaks(0); len(got) != 0 { t.Fatalf("leaks after close = %d, want 0", len(got)) }
}
