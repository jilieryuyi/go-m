package runtime

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestMemoryResourceRecoveryTaskStoreReturnsDetachedSnapshots(t *testing.T) {
	store := NewMemoryResourceRecoveryTaskStore()
	record := ResourceRecoveryTaskRecord{
		ID: recoveryTaskID("pool", "key"), Pool: "pool", Key: "key",
		State: ResourceRecoveryTaskPending, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if err := store.Save(context.Background(), record); err != nil { t.Fatal(err) }
	got, ok, err := store.Get(context.Background(), record.ID)
	if err != nil || !ok { t.Fatalf("Get = (%+v, %v, %v)", got, ok, err) }
	got.State = ResourceRecoveryTaskFailed
	listed, err := store.List(context.Background())
	if err != nil { t.Fatal(err) }
	if len(listed) != 1 || listed[0].State != ResourceRecoveryTaskPending {
		t.Fatalf("stored snapshot was mutated through Get: %+v", listed)
	}
}

func TestResourceRecoverySchedulerRestoresUnfinishedTasks(t *testing.T) {
	manager := NewResourceManager()
	lease, _, err := manager.Acquire(context.Background(), "pool", "restore", func(context.Context) (any, func(context.Context) error, error) {
		return "value", func(context.Context) error { return errors.New("cleanup failure") }, nil
	})
	if err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); err == nil { t.Fatal("expected initial cleanup failure") }

	store := NewMemoryResourceRecoveryTaskStore()
	record := ResourceRecoveryTaskRecord{
		ID: recoveryTaskID("pool", "restore"), Pool: "pool", Key: "restore",
		State: ResourceRecoveryTaskRunning, Attempts: 0,
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if err := store.Save(context.Background(), record); err != nil { t.Fatal(err) }
	scheduler, err := NewResourceRecoveryScheduler(manager, ResourceRecoverySchedulerConfig{
		Workers: 1, QueueCapacity: 4, MaxAttempts: 2,
		BaseBackoff: time.Millisecond, MaxBackoff: 2 * time.Millisecond, Store: store,
	})
	if err != nil { t.Fatal(err) }
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := scheduler.Close(ctx); err != nil { t.Fatalf("Close: %v", err) }
	got, ok, err := scheduler.Task(context.Background(), "pool", "restore")
	if err != nil || !ok { t.Fatalf("Task = (%+v, %v, %v)", got, ok, err) }
	if got.State != ResourceRecoveryTaskFailed || got.Attempts != 2 {
		t.Fatalf("restored task = %+v, want failed after two attempts", got)
	}
}

func TestResourceRecoverySchedulerPersistsTaskTransitions(t *testing.T) {
	manager := NewResourceManager()
	var cleanupCalls int
	lease, _, err := manager.Acquire(context.Background(), "pool", "persist", func(context.Context) (any, func(context.Context) error, error) {
		return "value", func(context.Context) error {
			cleanupCalls++
			if cleanupCalls == 1 { return errors.New("first failure") }
			return nil
		}, nil
	})
	if err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); err == nil { t.Fatal("expected initial cleanup failure") }
	store := NewMemoryResourceRecoveryTaskStore()
	scheduler, err := NewResourceRecoveryScheduler(manager, ResourceRecoverySchedulerConfig{
		Workers: 1, QueueCapacity: 2, MaxAttempts: 3,
		BaseBackoff: time.Millisecond, MaxBackoff: 2 * time.Millisecond, Store: store,
	})
	if err != nil { t.Fatal(err) }
	if err := scheduler.Schedule("pool", "persist"); err != nil { t.Fatal(err) }
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := scheduler.Close(ctx); err != nil { t.Fatal(err) }
	record, ok, err := scheduler.Task(context.Background(), "pool", "persist")
	if err != nil || !ok { t.Fatalf("Task = (%+v, %v, %v)", record, ok, err) }
	if record.State != ResourceRecoveryTaskSucceeded || record.Attempts != 1 || record.LastError != "" {
		t.Fatalf("persisted terminal record = %+v", record)
	}
}
