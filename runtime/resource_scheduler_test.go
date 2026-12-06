package runtime

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestResourceRecoverySchedulerRetriesAndDeduplicates(t *testing.T) {
	manager := NewResourceManager()
	var calls atomic.Int32
	retryStarted := make(chan struct{})
	unblockRetry := make(chan struct{})
	lease, _, err := manager.Acquire(context.Background(), "pool", "resource", func(context.Context) (any, func(context.Context) error, error) {
		return "value", func(context.Context) error {
			if calls.Add(1) == 1 { return errors.New("initial cleanup failure") }
			close(retryStarted)
			<-unblockRetry
			return nil
		}, nil
	})
	if err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); err == nil { t.Fatal("expected initial cleanup failure") }

	scheduler, err := NewResourceRecoveryScheduler(manager, ResourceRecoverySchedulerConfig{
		Workers: 1, QueueCapacity: 4, MaxAttempts: 3,
		BaseBackoff: time.Millisecond, MaxBackoff: 2 * time.Millisecond,
	})
	if err != nil { t.Fatal(err) }
	if err := scheduler.Schedule("pool", "resource"); err != nil { t.Fatal(err) }
	select {
	case <-retryStarted:
	case <-time.After(time.Second):
		t.Fatal("retry did not start")
	}
	if err := scheduler.Schedule("pool", "resource"); err != nil { t.Fatalf("duplicate schedule: %v", err) }
	close(unblockRetry)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := scheduler.Close(ctx); err != nil { t.Fatalf("Close: %v", err) }
	stats := scheduler.Stats()
	if stats.Succeeded != 1 || stats.Failed != 0 || stats.Attempts != 1 {
		t.Fatalf("stats = %+v, want one successful attempt", stats)
	}
	if got := manager.Stats(); got.Entries != 0 || got.FailedCleanup != 0 {
		t.Fatalf("manager stats after recovery = %+v", got)
	}
	if err := scheduler.Schedule("pool", "resource"); !errors.Is(err, ErrResourceRecoverySchedulerClosed) {
		t.Fatalf("Schedule after close = %v, want closed error", err)
	}
}

func TestResourceRecoverySchedulerRetriesToLimit(t *testing.T) {
	manager := NewResourceManager()
	var calls atomic.Int32
	lease, _, err := manager.Acquire(context.Background(), "pool", "persistent", func(context.Context) (any, func(context.Context) error, error) {
		return "value", func(context.Context) error {
			calls.Add(1)
			return errors.New("persistent cleanup failure")
		}, nil
	})
	if err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); err == nil { t.Fatal("expected initial cleanup failure") }
	scheduler, err := NewResourceRecoveryScheduler(manager, ResourceRecoverySchedulerConfig{
		Workers: 1, QueueCapacity: 2, MaxAttempts: 3,
		BaseBackoff: time.Millisecond, MaxBackoff: 2 * time.Millisecond,
	})
	if err != nil { t.Fatal(err) }
	if err := scheduler.Schedule("pool", "persistent"); err != nil { t.Fatal(err) }
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := scheduler.Close(ctx); err != nil { t.Fatalf("Close: %v", err) }
	stats := scheduler.Stats()
	if stats.Failed != 1 || stats.Succeeded != 0 || stats.Attempts != 3 {
		t.Fatalf("stats = %+v, want one failed task with three attempts", stats)
	}
	if got := calls.Load(); got != 4 { t.Fatalf("cleanup calls = %d, want initial plus three retries", got) }
}

func TestResourceRecoverySchedulerCloseHonorsWaitContext(t *testing.T) {
	manager := NewResourceManager()
	retryEntered := make(chan struct{})
	unblockRetry := make(chan struct{})
	var calls atomic.Int32
	lease, _, err := manager.Acquire(context.Background(), "pool", "blocked", func(context.Context) (any, func(context.Context) error, error) {
		return "value", func(context.Context) error {
			if calls.Add(1) == 2 {
				close(retryEntered)
				<-unblockRetry
			}
			return errors.New("cleanup failure")
		}, nil
	})
	if err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); err == nil { t.Fatal("expected initial failure") }
	scheduler, err := NewResourceRecoveryScheduler(manager, ResourceRecoverySchedulerConfig{
		Workers: 1, QueueCapacity: 1, MaxAttempts: 1,
	})
	if err != nil { t.Fatal(err) }
	if err := scheduler.Schedule("pool", "blocked"); err != nil { t.Fatal(err) }
	if err := scheduler.Schedule("pool", "blocked"); err != nil { t.Fatal(err) }
	select {
	case <-retryEntered:
	case <-time.After(time.Second):
		t.Fatal("retry did not start")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := scheduler.Close(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Close error = %v, want context.Canceled", err)
	}
	close(unblockRetry)
	if err := scheduler.Close(context.Background()); err != nil {
		t.Fatalf("second Close should wait for completion: %v", err)
	}
}


func TestResourceRecoverySchedulerCancelsScheduledTask(t *testing.T) {
	manager := NewResourceManager()
	var calls atomic.Int32
	retryStarted := make(chan struct{})
	lease, _, err := manager.Acquire(context.Background(), "pool", "cancel-me", func(context.Context) (any, func(context.Context) error, error) {
		return "value", func(context.Context) error {
			n := calls.Add(1)
			if n == 2 { close(retryStarted) }
			return errors.New("cleanup remains unavailable")
		}, nil
	})
	if err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); err == nil { t.Fatal("expected initial cleanup failure") }
	scheduler, err := NewResourceRecoveryScheduler(manager, ResourceRecoverySchedulerConfig{
		Workers: 1, QueueCapacity: 2, MaxAttempts: 5,
		BaseBackoff: time.Second, MaxBackoff: time.Second,
	})
	if err != nil { t.Fatal(err) }
	taskCtx, cancelTask := context.WithCancel(context.Background())
	if err := scheduler.ScheduleContext(taskCtx, "pool", "cancel-me"); err != nil { t.Fatal(err) }
	select {
	case <-retryStarted:
	case <-time.After(time.Second):
		t.Fatal("recovery attempt did not start")
	}
	cancelTask()
	closeCtx, cancelClose := context.WithTimeout(context.Background(), time.Second)
	defer cancelClose()
	if err := scheduler.Close(closeCtx); err != nil { t.Fatalf("Close: %v", err) }
	stats := scheduler.Stats()
	if stats.Attempts != 1 || stats.Canceled != 1 || stats.Failed != 0 {
		t.Fatalf("stats = %+v, want one canceled attempt", stats)
	}
	record, ok, err := scheduler.Task(context.Background(), "pool", "cancel-me")
	if err != nil || !ok { t.Fatalf("Task = (%+v, %v, %v)", record, ok, err) }
	if record.State != ResourceRecoveryTaskCanceled { t.Fatalf("task state = %q, want canceled", record.State) }
}
