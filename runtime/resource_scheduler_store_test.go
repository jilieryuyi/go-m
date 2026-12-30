package runtime

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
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


func TestResourceRecoverySchedulerPrunesTerminalHistoryAndPreservesActiveTasks(t *testing.T) {
	store := NewMemoryResourceRecoveryTaskStore()
	now := time.Now().UTC()
	records := []ResourceRecoveryTaskRecord{
		{ID: recoveryTaskID("pool", "old"), Pool: "pool", Key: "old", State: ResourceRecoveryTaskSucceeded, CreatedAt: now.Add(-3 * time.Hour), UpdatedAt: now.Add(-3 * time.Hour)},
		{ID: recoveryTaskID("pool", "middle"), Pool: "pool", Key: "middle", State: ResourceRecoveryTaskFailed, CreatedAt: now.Add(-2 * time.Hour), UpdatedAt: now.Add(-2 * time.Hour)},
		{ID: recoveryTaskID("pool", "new"), Pool: "pool", Key: "new", State: ResourceRecoveryTaskTimedOut, CreatedAt: now.Add(-time.Hour), UpdatedAt: now.Add(-time.Hour)},
		{ID: recoveryTaskID("pool", "pending"), Pool: "pool", Key: "pending", State: ResourceRecoveryTaskPending, CreatedAt: now, UpdatedAt: now},
		{ID: recoveryTaskID("pool", "running"), Pool: "pool", Key: "running", State: ResourceRecoveryTaskRunning, CreatedAt: now, UpdatedAt: now},
	}
	scheduler, err := NewResourceRecoveryScheduler(NewResourceManager(), ResourceRecoverySchedulerConfig{Store: store, QueueCapacity: 4})
	if err != nil { t.Fatal(err) }
	defer scheduler.Close(context.Background())
	for _, record := range records {
		if err := store.Save(context.Background(), record); err != nil { t.Fatal(err) }
	}

	deleted, err := scheduler.PruneTerminalTasks(context.Background(), 1, 0)
	if err != nil { t.Fatal(err) }
	if deleted != 2 { t.Fatalf("deleted = %d, want 2", deleted) }
	remaining, err := scheduler.Tasks(context.Background())
	if err != nil { t.Fatal(err) }
	if len(remaining) != 3 { t.Fatalf("remaining records = %d, want newest terminal plus two active records: %+v", len(remaining), remaining) }
	states := make(map[string]ResourceRecoveryTaskState, len(remaining))
	for _, record := range remaining { states[record.Key] = record.State }
	if states["new"] != ResourceRecoveryTaskTimedOut || states["pending"] != ResourceRecoveryTaskPending || states["running"] != ResourceRecoveryTaskRunning {
		t.Fatalf("pruning removed or changed a protected record: %+v", states)
	}
}

func TestResourceRecoverySchedulerPrunesByAgeAndValidatesLimits(t *testing.T) {
	store := NewMemoryResourceRecoveryTaskStore()
	now := time.Now().UTC()
	scheduler, err := NewResourceRecoveryScheduler(NewResourceManager(), ResourceRecoverySchedulerConfig{Store: store})
	if err != nil { t.Fatal(err) }
	defer scheduler.Close(context.Background())
	for _, item := range []struct{key string; state ResourceRecoveryTaskState; age time.Duration}{
		{"expired", ResourceRecoveryTaskCanceled, 2 * time.Hour},
		{"fresh", ResourceRecoveryTaskSucceeded, time.Minute},
		{"active", ResourceRecoveryTaskRunning, 3 * time.Hour},
	} {
		record := ResourceRecoveryTaskRecord{
			ID: recoveryTaskID("pool", item.key), Pool: "pool", Key: item.key,
			State: item.state, CreatedAt: now.Add(-item.age), UpdatedAt: now.Add(-item.age),
		}
		if err := store.Save(context.Background(), record); err != nil { t.Fatal(err) }
	}
	deleted, err := scheduler.PruneTerminalTasks(context.Background(), 0, time.Hour)
	if err != nil { t.Fatal(err) }
	if deleted != 1 { t.Fatalf("deleted = %d, want one expired terminal record", deleted) }
	for _, key := range []string{"fresh", "active"} {
		if _, ok, err := scheduler.Task(context.Background(), "pool", key); err != nil || !ok {
			t.Fatalf("Task(%q) = (%v, %v), want retained", key, ok, err)
		}
	}
	if _, err := scheduler.PruneTerminalTasks(context.Background(), -1, 0); err == nil {
		t.Fatal("expected negative record limit to be rejected")
	}
	if _, err := scheduler.PruneTerminalTasks(context.Background(), 0, -time.Second); err == nil {
		t.Fatal("expected negative age limit to be rejected")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := scheduler.PruneTerminalTasks(ctx, 1, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled prune error = %v, want context.Canceled", err)
	}
}

func TestResourceRecoverySchedulerPruningRequiresDeleterCapability(t *testing.T) {
	store := &readOnlyRecoveryTaskStore{}
	scheduler, err := NewResourceRecoveryScheduler(NewResourceManager(), ResourceRecoverySchedulerConfig{Store: store})
	if err != nil { t.Fatal(err) }
	defer scheduler.Close(context.Background())
	if _, err := scheduler.PruneTerminalTasks(context.Background(), 1, 0); err == nil {
		t.Fatal("expected unsupported deletion capability error")
	}
}

type readOnlyRecoveryTaskStore struct{}

func (*readOnlyRecoveryTaskStore) Save(context.Context, ResourceRecoveryTaskRecord) error { return nil }
func (*readOnlyRecoveryTaskStore) Get(context.Context, string) (ResourceRecoveryTaskRecord, bool, error) {
	return ResourceRecoveryTaskRecord{}, false, nil
}
func (*readOnlyRecoveryTaskStore) List(context.Context) ([]ResourceRecoveryTaskRecord, error) {
	return nil, nil
}


func TestResourceRecoverySchedulerPrioritizesReadyTasks(t *testing.T) {
	manager := NewResourceManager()
	started := make(chan struct{})
	releaseBlocker := make(chan struct{})
	var mu sync.Mutex
	var order []string
	for _, key := range []string{"blocker", "low", "high"} {
		key := key
		var calls int
		lease, _, err := manager.Acquire(context.Background(), "priority", key, func(context.Context) (any, func(context.Context) error, error) {
			return key, func(context.Context) error {
				calls++
				if calls == 1 { return errors.New("initial cleanup failure") }
				if key == "blocker" { close(started); <-releaseBlocker; return nil }
				mu.Lock(); order = append(order, key); mu.Unlock()
				return nil
			}, nil
		})
		if err != nil { t.Fatal(err) }
		if err := lease.Release(context.Background()); err == nil { t.Fatal("expected initial cleanup failure") }
	}
	scheduler, err := NewResourceRecoveryScheduler(manager, ResourceRecoverySchedulerConfig{Workers: 1, QueueCapacity: 4, MaxAttempts: 1})
	if err != nil { t.Fatal(err) }
	if err := scheduler.Schedule("priority", "blocker"); err != nil { t.Fatal(err) }
	select { case <-started: case <-time.After(time.Second): t.Fatal("blocker did not start") }
	if err := scheduler.ScheduleWithOptions(context.Background(), "priority", "low", ResourceRecoveryTaskOptions{Priority: 1}); err != nil { t.Fatal(err) }
	if err := scheduler.ScheduleWithOptions(context.Background(), "priority", "high", ResourceRecoveryTaskOptions{Priority: 10}); err != nil { t.Fatal(err) }
	close(releaseBlocker)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second); defer cancel()
	if err := scheduler.Close(ctx); err != nil { t.Fatal(err) }
	mu.Lock(); defer mu.Unlock()
	if len(order) != 2 || order[0] != "high" || order[1] != "low" { t.Fatalf("execution order = %v, want [high low]", order) }
}

func TestResourceRecoverySchedulerWaitsForDependenciesAndPropagatesFailure(t *testing.T) {
	manager := NewResourceManager()
	var mu sync.Mutex
	var order []string
	for _, key := range []string{"root", "child"} {
		key := key
		var calls int
		lease, _, err := manager.Acquire(context.Background(), "dependency", key, func(context.Context) (any, func(context.Context) error, error) {
			return key, func(context.Context) error {
				calls++
				if calls == 1 { return errors.New("initial cleanup failure") }
				mu.Lock(); order = append(order, key); mu.Unlock()
				return nil
			}, nil
		})
		if err != nil { t.Fatal(err) }
		if err := lease.Release(context.Background()); err == nil { t.Fatal("expected initial cleanup failure") }
	}
	store := NewMemoryResourceRecoveryTaskStore()
	root := ResourceRecoveryTaskRecord{ID: recoveryTaskID("dependency", "root"), Pool: "dependency", Key: "root", State: ResourceRecoveryTaskPending, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if err := store.Save(context.Background(), root); err != nil { t.Fatal(err) }
	scheduler, err := NewResourceRecoveryScheduler(manager, ResourceRecoverySchedulerConfig{Workers: 1, QueueCapacity: 4, MaxAttempts: 1, Store: store})
	if err != nil { t.Fatal(err) }
	if err := scheduler.ScheduleWithOptions(context.Background(), "dependency", "child", ResourceRecoveryTaskOptions{Priority: 100, DependsOn: []string{root.ID}}); err != nil { t.Fatal(err) }
	if err := scheduler.Schedule("dependency", "root"); err != nil { t.Fatal(err) }
	ctx, cancel := context.WithTimeout(context.Background(), time.Second); defer cancel()
	if err := scheduler.Close(ctx); err != nil { t.Fatal(err) }
	mu.Lock(); defer mu.Unlock()
	if len(order) != 2 || order[0] != "root" || order[1] != "child" { t.Fatalf("execution order = %v, want [root child]", order) }
}

func TestMemoryResourceRecoveryTaskStoreDetachesDependencySlices(t *testing.T) {
	store := NewMemoryResourceRecoveryTaskStore()
	record := ResourceRecoveryTaskRecord{ID: recoveryTaskID("pool", "child"), Pool: "pool", Key: "child", State: ResourceRecoveryTaskPending, DependsOn: []string{"pool\\x00root"}}
	if err := store.Save(context.Background(), record); err != nil { t.Fatal(err) }
	record.DependsOn[0] = "mutated-input"
	got, ok, err := store.Get(context.Background(), record.ID)
	if err != nil || !ok { t.Fatalf("Get = (%+v, %v, %v)", got, ok, err) }
	got.DependsOn[0] = "mutated-output"
	listed, err := store.List(context.Background())
	if err != nil { t.Fatal(err) }
	if listed[0].DependsOn[0] != "pool\\x00root" { t.Fatalf("dependency slice was not detached: %+v", listed[0].DependsOn) }
}

func TestResourceRecoverySchedulerRejectsUnknownDependency(t *testing.T) {
	scheduler, err := NewResourceRecoveryScheduler(NewResourceManager(), ResourceRecoverySchedulerConfig{})
	if err != nil { t.Fatal(err) }
	defer scheduler.Close(context.Background())
	if err := scheduler.ScheduleWithOptions(context.Background(), "pool", "child", ResourceRecoveryTaskOptions{DependsOn: []string{"missing"}}); err == nil {
		t.Fatal("expected unknown dependency to be rejected")
	}
}


func TestResourceRecoverySchedulerRejectsDependencyCycles(t *testing.T) {
	store := NewMemoryResourceRecoveryTaskStore()
	root := ResourceRecoveryTaskRecord{ID: recoveryTaskID("cycle", "root"), Pool: "cycle", Key: "root", State: ResourceRecoveryTaskFailed, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	child := ResourceRecoveryTaskRecord{ID: recoveryTaskID("cycle", "child"), Pool: "cycle", Key: "child", State: ResourceRecoveryTaskPending, DependsOn: []string{root.ID}, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if err := store.Save(context.Background(), root); err != nil { t.Fatal(err) }
	if err := store.Save(context.Background(), child); err != nil { t.Fatal(err) }
	scheduler, err := NewResourceRecoveryScheduler(NewResourceManager(), ResourceRecoverySchedulerConfig{Store: store})
	if err != nil { t.Fatal(err) }
	defer scheduler.Close(context.Background())
	if err := scheduler.ScheduleWithOptions(context.Background(), "cycle", "root", ResourceRecoveryTaskOptions{DependsOn: []string{child.ID}}); err == nil {
		t.Fatal("expected dependency cycle to be rejected")
	}
}


func TestResourceRecoveryPruningPreservesPrerequisitesOfPendingTasks(t *testing.T) {
	store := NewMemoryResourceRecoveryTaskStore()
	scheduler, err := NewResourceRecoveryScheduler(NewResourceManager(), ResourceRecoverySchedulerConfig{Store: store})
	if err != nil { t.Fatal(err) }
	defer scheduler.Close(context.Background())
	now := time.Now()
	dependency := ResourceRecoveryTaskRecord{ID: recoveryTaskID("pool", "dependency"), Pool: "pool", Key: "dependency", State: ResourceRecoveryTaskSucceeded, CreatedAt: now.Add(-time.Hour), UpdatedAt: now.Add(-time.Hour)}
	dependent := ResourceRecoveryTaskRecord{ID: recoveryTaskID("pool", "dependent"), Pool: "pool", Key: "dependent", State: ResourceRecoveryTaskPending, DependsOn: []string{dependency.ID}, CreatedAt: now, UpdatedAt: now}
	if err := store.Save(context.Background(), dependency); err != nil { t.Fatal(err) }
	if err := store.Save(context.Background(), dependent); err != nil { t.Fatal(err) }
	deleted, err := scheduler.PruneTerminalTasks(context.Background(), 0, time.Minute)
	if err != nil { t.Fatal(err) }
	if deleted != 0 { t.Fatalf("deleted = %d, want prerequisite retained", deleted) }
	if _, ok, err := store.Get(context.Background(), dependency.ID); err != nil || !ok {
		t.Fatalf("active task prerequisite missing after pruning: ok=%v err=%v", ok, err)
	}
}


func TestResourceRecoverySchedulerPropagatesFailedPrerequisite(t *testing.T) {
	manager := NewResourceManager()
	var childCalls int
	for _, key := range []string{"root", "child"} {
		key := key
		var calls int
		lease, _, err := manager.Acquire(context.Background(), "dependency-failure", key, func(context.Context) (any, func(context.Context) error, error) {
			return key, func(context.Context) error {
				calls++
				if calls == 1 { return errors.New("initial cleanup failure") }
				if key == "root" { return errors.New("root cleanup failed permanently") }
				childCalls++
				return nil
			}, nil
		})
		if err != nil { t.Fatal(err) }
		if err := lease.Release(context.Background()); err == nil { t.Fatal("expected initial cleanup failure") }
	}
	store := NewMemoryResourceRecoveryTaskStore()
	root := ResourceRecoveryTaskRecord{ID: recoveryTaskID("dependency-failure", "root"), Pool: "dependency-failure", Key: "root", State: ResourceRecoveryTaskPending, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if err := store.Save(context.Background(), root); err != nil { t.Fatal(err) }
	scheduler, err := NewResourceRecoveryScheduler(manager, ResourceRecoverySchedulerConfig{Workers: 1, QueueCapacity: 4, MaxAttempts: 1, Store: store})
	if err != nil { t.Fatal(err) }
	if err := scheduler.ScheduleWithOptions(context.Background(), "dependency-failure", "child", ResourceRecoveryTaskOptions{DependsOn: []string{root.ID}}); err != nil { t.Fatal(err) }
	if err := scheduler.Schedule("dependency-failure", "root"); err != nil { t.Fatal(err) }
	ctx, cancel := context.WithTimeout(context.Background(), time.Second); defer cancel()
	if err := scheduler.Close(ctx); err != nil { t.Fatal(err) }
	child, ok, err := scheduler.Task(context.Background(), "dependency-failure", "child")
	if err != nil || !ok { t.Fatalf("child task = (%+v, %v, %v)", child, ok, err) }
	if child.State != ResourceRecoveryTaskFailed || child.LastError == "" || childCalls != 0 {
		t.Fatalf("failed prerequisite was not propagated: task=%+v childCalls=%d", child, childCalls)
	}
}


func TestResourceRecoverySchedulerPersistsAttemptHistoryAndTimingStats(t *testing.T) {
	manager := NewResourceManager()
	var cleanupCalls int
	lease, _, err := manager.Acquire(context.Background(), "history", "item", func(context.Context) (any, func(context.Context) error, error) {
		return "item", func(context.Context) error {
			cleanupCalls++
			time.Sleep(time.Millisecond)
			if cleanupCalls <= 2 { return errors.New("transient cleanup failure") }
			return nil
		}, nil
	})
	if err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); err == nil { t.Fatal("expected first cleanup to fail") }
	store := NewMemoryResourceRecoveryTaskStore()
	scheduler, err := NewResourceRecoveryScheduler(manager, ResourceRecoverySchedulerConfig{
		Workers: 1, QueueCapacity: 2, MaxAttempts: 2,
		BaseBackoff: time.Millisecond, MaxBackoff: time.Millisecond, Store: store,
	})
	if err != nil { t.Fatal(err) }
	if err := scheduler.Schedule("history", "item"); err != nil { t.Fatal(err) }
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := scheduler.Close(ctx); err != nil { t.Fatal(err) }
	record, ok, err := scheduler.Task(context.Background(), "history", "item")
	if err != nil || !ok { t.Fatalf("Task = (%+v, %v, %v)", record, ok, err) }
	if record.State != ResourceRecoveryTaskSucceeded || len(record.History) != 2 {
		t.Fatalf("task history = state %q, attempts %+v", record.State, record.History)
	}
	if record.History[0].State != ResourceRecoveryTaskFailed || record.History[1].State != ResourceRecoveryTaskSucceeded {
		t.Fatalf("unexpected attempt states: %+v", record.History)
	}
	if record.History[0].FinishedAt.Before(record.History[0].StartedAt) || record.History[1].FinishedAt.Before(record.History[1].StartedAt) {
		t.Fatalf("invalid attempt timestamps: %+v", record.History)
	}
	stats := scheduler.Stats()
	if stats.Attempts != 2 || stats.TotalExecutionTime <= 0 || stats.TotalQueueWait < 0 {
		t.Fatalf("unexpected scheduler timing stats: %+v", stats)
	}
}

func TestResourceRecoveryTaskStoreDeepCopiesAttemptHistory(t *testing.T) {
	store := NewMemoryResourceRecoveryTaskStore()
	record := ResourceRecoveryTaskRecord{
		ID: recoveryTaskID("history", "copy"), Pool: "history", Key: "copy",
		State: ResourceRecoveryTaskSucceeded,
		History: []ResourceRecoveryAttemptRecord{{Number: 1, State: ResourceRecoveryTaskSucceeded}},
	}
	if err := store.Save(context.Background(), record); err != nil { t.Fatal(err) }
	record.History[0].Number = 99
	got, ok, err := store.Get(context.Background(), record.ID)
	if err != nil || !ok { t.Fatalf("Get = (%+v, %v, %v)", got, ok, err) }
	got.History[0].Number = 77
	listed, err := store.List(context.Background())
	if err != nil { t.Fatal(err) }
	if listed[0].History[0].Number != 1 { t.Fatalf("attempt history was not detached: %+v", listed[0].History) }
}

func TestResourceRecoverySchedulerRejectsNegativePriorityAgingInterval(t *testing.T) {
	_, err := NewResourceRecoveryScheduler(NewResourceManager(), ResourceRecoverySchedulerConfig{PriorityAgingInterval: -time.Second})
	if err == nil { t.Fatal("expected negative priority aging interval to be rejected") }
}

func TestResourceRecoverySchedulerAgesWaitingTasks(t *testing.T) {
	scheduler := &ResourceRecoveryScheduler{config: ResourceRecoverySchedulerConfig{PriorityAgingInterval: time.Millisecond}}
	old := resourceRecoveryTask{record: ResourceRecoveryTaskRecord{Priority: 0, CreatedAt: time.Now().Add(-10 * time.Millisecond)}}
	newer := resourceRecoveryTask{record: ResourceRecoveryTaskRecord{Priority: 5, CreatedAt: time.Now()}}
	if scheduler.effectivePriority(old) <= scheduler.effectivePriority(newer) {
		t.Fatalf("aged task should overtake newer high-priority task: old=%d new=%d", scheduler.effectivePriority(old), scheduler.effectivePriority(newer))
	}
}


func TestResourceRecoverySchedulerPropagatesCanceledPrerequisite(t *testing.T) {
	store := NewMemoryResourceRecoveryTaskStore()
	now := time.Now()
	root := ResourceRecoveryTaskRecord{
		ID: recoveryTaskID("cancel-chain", "root"), Pool: "cancel-chain", Key: "root",
		State: ResourceRecoveryTaskCanceled, CreatedAt: now, UpdatedAt: now,
	}
	child := ResourceRecoveryTaskRecord{
		ID: recoveryTaskID("cancel-chain", "child"), Pool: "cancel-chain", Key: "child",
		State: ResourceRecoveryTaskPending, DependsOn: []string{root.ID}, CreatedAt: now, UpdatedAt: now,
	}
	if err := store.Save(context.Background(), root); err != nil { t.Fatal(err) }
	if err := store.Save(context.Background(), child); err != nil { t.Fatal(err) }
	scheduler, err := NewResourceRecoveryScheduler(NewResourceManager(), ResourceRecoverySchedulerConfig{Store: store})
	if err != nil { t.Fatal(err) }
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := scheduler.Close(ctx); err != nil { t.Fatal(err) }
	got, ok, err := scheduler.Task(context.Background(), "cancel-chain", "child")
	if err != nil || !ok { t.Fatalf("child task = (%+v, %v, %v)", got, ok, err) }
	if got.State != ResourceRecoveryTaskCanceled { t.Fatalf("child state = %q, want canceled", got.State) }
}


func TestResourceRecoverySchedulerPauseResume(t *testing.T) {
	manager := NewResourceManager()
	var calls int
	lease, _, err := manager.Acquire(context.Background(), "lifecycle", "resume", func(context.Context) (any, func(context.Context) error, error) {
		return "resume", func(context.Context) error {
			calls++
			if calls == 1 { return errors.New("initial failure") }
			return nil
		}, nil
	})
	if err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); err == nil { t.Fatal("expected initial cleanup failure") }
	scheduler, err := NewResourceRecoveryScheduler(manager, ResourceRecoverySchedulerConfig{Workers: 1, MaxAttempts: 1})
	if err != nil { t.Fatal(err) }
	if err := scheduler.Pause(); err != nil { t.Fatal(err) }
	if err := scheduler.Schedule("lifecycle", "resume"); err != nil { t.Fatal(err) }
	if stats := scheduler.Stats(); stats.Queued != 1 || stats.Running != 0 { t.Fatalf("paused scheduler dispatched work: %+v", stats) }
	if err := scheduler.Resume(); err != nil { t.Fatal(err) }
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := scheduler.Close(ctx); err != nil { t.Fatal(err) }
	record, ok, err := scheduler.Task(context.Background(), "lifecycle", "resume")
	if err != nil || !ok { t.Fatalf("task = (%+v, %v, %v)", record, ok, err) }
	if record.State != ResourceRecoveryTaskSucceeded { t.Fatalf("task state = %q, want succeeded", record.State) }
}

func TestResourceRecoverySchedulerCancelsQueuedTaskWhilePaused(t *testing.T) {
	manager := NewResourceManager()
	lease, _, err := manager.Acquire(context.Background(), "lifecycle", "cancel-queued", func(context.Context) (any, func(context.Context) error, error) {
		return "cancel-queued", func(context.Context) error { return errors.New("initial failure") }, nil
	})
	if err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); err == nil { t.Fatal("expected initial cleanup failure") }
	scheduler, err := NewResourceRecoveryScheduler(manager, ResourceRecoverySchedulerConfig{Workers: 1})
	if err != nil { t.Fatal(err) }
	if err := scheduler.Pause(); err != nil { t.Fatal(err) }
	if err := scheduler.Schedule("lifecycle", "cancel-queued"); err != nil { t.Fatal(err) }
	if err := scheduler.CancelTask("lifecycle", "cancel-queued"); err != nil { t.Fatal(err) }
	record, ok, err := scheduler.Task(context.Background(), "lifecycle", "cancel-queued")
	if err != nil || !ok { t.Fatalf("task = (%+v, %v, %v)", record, ok, err) }
	if record.State != ResourceRecoveryTaskCanceled { t.Fatalf("task state = %q, want canceled", record.State) }
	if stats := scheduler.Stats(); stats.Canceled != 1 || stats.Queued != 0 { t.Fatalf("cancel stats = %+v", stats) }
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := scheduler.Close(ctx); err != nil { t.Fatal(err) }
}

func TestResourceRecoverySchedulerCancelsRunningTask(t *testing.T) {
	manager := NewResourceManager()
	started := make(chan struct{})
	var cleanupCalls atomic.Int32
	lease, _, err := manager.Acquire(context.Background(), "lifecycle", "cancel-running", func(context.Context) (any, func(context.Context) error, error) {
		return "cancel-running", func(ctx context.Context) error {
			// The initial release fails fast so the task becomes retryable; the
			// scheduler's retry then blocks until CancelTask interrupts it.
			if cleanupCalls.Add(1) == 1 { return errors.New("initial cleanup failure") }
			select { case <-started: default: close(started) }
			<-ctx.Done()
			return ctx.Err()
		}, nil
	})
	if err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); err == nil { t.Fatal("expected initial cleanup failure") }
	scheduler, err := NewResourceRecoveryScheduler(manager, ResourceRecoverySchedulerConfig{Workers: 1, MaxAttempts: 2})
	if err != nil { t.Fatal(err) }
	if err := scheduler.Schedule("lifecycle", "cancel-running"); err != nil { t.Fatal(err) }
	select { case <-started: case <-time.After(time.Second): t.Fatal("cleanup callback did not start") }
	if err := scheduler.CancelTask("lifecycle", "cancel-running"); err != nil { t.Fatal(err) }
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := scheduler.Close(ctx); err != nil { t.Fatal(err) }
	record, ok, err := scheduler.Task(context.Background(), "lifecycle", "cancel-running")
	if err != nil || !ok { t.Fatalf("task = (%+v, %v, %v)", record, ok, err) }
	if record.State != ResourceRecoveryTaskCanceled { t.Fatalf("task state = %q, want canceled", record.State) }
}

func TestResourceRecoverySchedulerRejectsCancelOfUnknownTask(t *testing.T) {
	scheduler, err := NewResourceRecoveryScheduler(NewResourceManager(), ResourceRecoverySchedulerConfig{})
	if err != nil { t.Fatal(err) }
	if err := scheduler.CancelTask("missing", "task"); !errors.Is(err, ErrResourceRecoveryTaskNotFound) {
		t.Fatalf("CancelTask error = %v, want ErrResourceRecoveryTaskNotFound", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := scheduler.Close(ctx); err != nil { t.Fatal(err) }
}


func TestResourceRecoverySchedulerPoolConcurrencyLimits(t *testing.T) {
	store := NewMemoryResourceRecoveryTaskStore()
	now := time.Now()
	scheduler := &ResourceRecoveryScheduler{
		store: store,
		config: ResourceRecoverySchedulerConfig{PoolConcurrencyLimits: map[string]int{"pool-a": 1, "pool-b": 1}},
		runningByPool: map[string]int{"pool-a": 1},
		pending: make(map[resourceRecoveryTaskKey]struct{}),
		cancels: make(map[resourceRecoveryTaskKey]context.CancelFunc),
	}
	scheduler.queueChanged = sync.NewCond(&scheduler.mu)
	for _, item := range []struct{pool,key string; priority int}{
		{pool:"pool-a", key:"blocked-high", priority:100},
		{pool:"pool-b", key:"eligible-low", priority:1},
	} {
		record := ResourceRecoveryTaskRecord{ID:recoveryTaskID(item.pool,item.key), Pool:item.pool, Key:item.key, State:ResourceRecoveryTaskPending, Priority:item.priority, CreatedAt:now, UpdatedAt:now}
		if err := store.Save(context.Background(), record); err != nil { t.Fatal(err) }
		ctx,cancel := context.WithCancel(context.Background())
		task := resourceRecoveryTask{pool:item.pool,key:item.key,ctx:ctx,record:record,sequence:uint64(len(scheduler.queue)+1)}
		scheduler.queue=append(scheduler.queue,task)
		scheduler.pending[resourceRecoveryTaskKey{pool:item.pool,key:item.key}]=struct{}{}
		scheduler.cancels[resourceRecoveryTaskKey{pool:item.pool,key:item.key}]=cancel
	}
	task, ok := scheduler.nextTask()
	if !ok { t.Fatal("expected an eligible task") }
	if task.pool != "pool-b" || task.key != "eligible-low" {
		t.Fatalf("nextTask selected %s/%s; want eligible pool-b task despite lower priority", task.pool, task.key)
	}
	if scheduler.runningByPool["pool-b"] != 1 || scheduler.running != 1 {
		t.Fatalf("pool running counters not updated: global=%d pools=%v", scheduler.running, scheduler.runningByPool)
	}
	for _, cancel := range scheduler.cancels { cancel() }
}

func TestResourceRecoverySchedulerPoolConcurrencyLimitValidation(t *testing.T) {
	for _, limits := range []map[string]int{
		{"": 1},
		{"pool": 0},
		{"pool": -1},
	} {
		if _, err := NewResourceRecoveryScheduler(NewResourceManager(), ResourceRecoverySchedulerConfig{PoolConcurrencyLimits: limits}); err == nil {
			t.Fatalf("expected invalid pool concurrency limits to be rejected: %#v", limits)
		}
	}
}

func TestResourceRecoverySchedulerStatsDetachPoolCounters(t *testing.T) {
	scheduler := &ResourceRecoveryScheduler{
		runningByPool: map[string]int{"pool-a": 2},
		queue: []resourceRecoveryTask{{pool:"pool-a"},{pool:"pool-b"}},
	}
	stats := scheduler.Stats()
	stats.PoolRunning["pool-a"] = 99
	stats.PoolQueued["pool-a"] = 99
	if scheduler.runningByPool["pool-a"] != 2 {
		t.Fatal("Stats PoolRunning map aliases scheduler state")
	}
	if scheduler.Stats().PoolQueued["pool-a"] != 1 {
		t.Fatal("Stats PoolQueued map aliases scheduler queue")
	}
}


func TestResourceRecoverySchedulerRunsRegisteredExecutorAndPersistsResult(t *testing.T) {
	store := NewMemoryResourceRecoveryTaskStore()
	executorCalls := 0
	scheduler, err := NewResourceRecoveryScheduler(NewResourceManager(), ResourceRecoverySchedulerConfig{
		Workers: 1, Store: store,
		Executors: map[string]ResourceRecoveryExecutor{
			"compile": func(ctx context.Context, task ResourceRecoveryTaskRecord) ([]byte, error) {
				executorCalls++
				if task.Pool != "build" || task.Key != "module" || string(task.Payload) != "source" {
					t.Fatalf("executor received unexpected task: %+v", task)
				}
				return []byte("artifact"), nil
			},
		},
	})
	if err != nil { t.Fatal(err) }
	options := ResourceRecoveryTaskOptions{Executor:"compile", Payload:[]byte("source")}
	if err := scheduler.ScheduleWithOptions(context.Background(), "build", "module", options); err != nil { t.Fatal(err) }
	options.Payload[0] = 'X'
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := scheduler.Close(ctx); err != nil { t.Fatal(err) }
	record, ok, err := scheduler.Task(context.Background(), "build", "module")
	if err != nil || !ok { t.Fatalf("task = (%+v, %v, %v)", record, ok, err) }
	if record.State != ResourceRecoveryTaskSucceeded || string(record.Result) != "artifact" || executorCalls != 1 {
		t.Fatalf("executor result not persisted: state=%q result=%q calls=%d", record.State, record.Result, executorCalls)
	}
}

func TestResourceRecoverySchedulerRejectsUnregisteredExecutor(t *testing.T) {
	scheduler, err := NewResourceRecoveryScheduler(NewResourceManager(), ResourceRecoverySchedulerConfig{})
	if err != nil { t.Fatal(err) }
	err = scheduler.ScheduleWithOptions(context.Background(), "pool", "key", ResourceRecoveryTaskOptions{Executor:"missing"})
	if !errors.Is(err, ErrResourceRecoveryExecutorNotFound) { t.Fatalf("ScheduleWithOptions error = %v", err) }
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := scheduler.Close(ctx); err != nil { t.Fatal(err) }
}

func TestResourceRecoveryTaskStoreDeepCopiesExecutorPayloadAndResult(t *testing.T) {
	store := NewMemoryResourceRecoveryTaskStore()
	record := ResourceRecoveryTaskRecord{
		ID:recoveryTaskID("executor","copy"), Pool:"executor", Key:"copy",
		State:ResourceRecoveryTaskSucceeded, Executor:"test",
		Payload:[]byte("input"), Result:[]byte("output"),
	}
	if err := store.Save(context.Background(), record); err != nil { t.Fatal(err) }
	record.Payload[0] = 'X'
	record.Result[0] = 'Y'
	got, ok, err := store.Get(context.Background(), record.ID)
	if err != nil || !ok { t.Fatalf("Get = (%+v, %v, %v)", got, ok, err) }
	if string(got.Payload) != "input" || string(got.Result) != "output" { t.Fatalf("store retained caller byte slices: %+v", got) }
	got.Payload[0] = 'Z'
	got.Result[0] = 'Z'
	listed, err := store.List(context.Background())
	if err != nil { t.Fatal(err) }
	if string(listed[0].Payload) != "input" || string(listed[0].Result) != "output" { t.Fatalf("Get snapshot aliases stored bytes: %+v", listed[0]) }
}


func TestMemoryResourceRecoveryTaskStoreEnforcesStateMachineAndRecordsEvents(t *testing.T) {
	store := NewMemoryResourceRecoveryTaskStore()
	record := ResourceRecoveryTaskRecord{ID:recoveryTaskID("state","machine"), Pool:"state", Key:"machine", State:ResourceRecoveryTaskPending, CreatedAt:time.Now(), UpdatedAt:time.Now()}
	if err := store.Save(context.Background(), record); err != nil { t.Fatal(err) }
	record.State = ResourceRecoveryTaskRunning
	if err := store.Save(context.Background(), record); err != nil { t.Fatal(err) }
	record.State = ResourceRecoveryTaskSucceeded
	if err := store.Save(context.Background(), record); err != nil { t.Fatal(err) }
	record.State = ResourceRecoveryTaskFailed
	if err := store.Save(context.Background(), record); !errors.Is(err, ErrResourceRecoveryInvalidTransition) { t.Fatalf("terminal transition error = %v", err) }
	events, err := store.ListEvents(context.Background(), record.ID)
	if err != nil { t.Fatal(err) }
	if len(events) != 3 { t.Fatalf("event count = %d, want 3: %+v", len(events), events) }
	want := []ResourceRecoveryTaskState{ResourceRecoveryTaskPending, ResourceRecoveryTaskRunning, ResourceRecoveryTaskSucceeded}
	for i, event := range events {
		if event.Sequence != uint64(i+1) || event.To != want[i] || event.TaskID != record.ID { t.Fatalf("event[%d] = %+v", i, event) }
	}
}

func TestMemoryResourceRecoveryTaskStoreAllowsExplicitRescheduleAfterFailure(t *testing.T) {
	store := NewMemoryResourceRecoveryTaskStore()
	record := ResourceRecoveryTaskRecord{ID:recoveryTaskID("retry-state","key"), Pool:"retry-state", Key:"key", State:ResourceRecoveryTaskPending}
	if err := store.Save(context.Background(), record); err != nil { t.Fatal(err) }
	record.State = ResourceRecoveryTaskRunning
	if err := store.Save(context.Background(), record); err != nil { t.Fatal(err) }
	record.State = ResourceRecoveryTaskFailed
	if err := store.Save(context.Background(), record); err != nil { t.Fatal(err) }
	record.State = ResourceRecoveryTaskPending
	if err := store.Save(context.Background(), record); err != nil { t.Fatalf("explicit reschedule failed: %v", err) }
}


func TestResourceRecoverySchedulerExposesTaskEvents(t *testing.T) {
	scheduler, err := NewResourceRecoveryScheduler(NewResourceManager(), ResourceRecoverySchedulerConfig{Workers:1, Executors:map[string]ResourceRecoveryExecutor{
		"echo":func(ctx context.Context, task ResourceRecoveryTaskRecord) ([]byte,error) { return append([]byte(nil), task.Payload...), nil },
	}})
	if err != nil { t.Fatal(err) }
	if err := scheduler.ScheduleWithOptions(context.Background(), "events", "task", ResourceRecoveryTaskOptions{Executor:"echo", Payload:[]byte("event")}); err != nil { t.Fatal(err) }
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := scheduler.Close(ctx); err != nil { t.Fatal(err) }
	events, err := scheduler.TaskEvents(context.Background(), "events", "task")
	if err != nil { t.Fatal(err) }
	if len(events) < 3 { t.Fatalf("events = %+v, want pending/running/succeeded transitions", events) }
	if events[0].To != ResourceRecoveryTaskPending || events[len(events)-1].To != ResourceRecoveryTaskSucceeded { t.Fatalf("unexpected task event lifecycle: %+v", events) }
}


func TestResourceRecoveryTaskEventDispatcherFiltersAndCountsDrops(t *testing.T) {
	dispatcher := NewResourceRecoveryTaskEventDispatcher()
	sub, err := dispatcher.Subscribe(ResourceRecoveryTaskEventFilter{Pool:"wanted"}, 1)
	if err != nil { t.Fatal(err) }
	defer sub.Close()
	dispatcher.Publish(ResourceRecoveryTaskEvent{TaskID:"ignored", Pool:"other"})
	dispatcher.Publish(ResourceRecoveryTaskEvent{TaskID:"one", Pool:"wanted", To:ResourceRecoveryTaskPending})
	dispatcher.Publish(ResourceRecoveryTaskEvent{TaskID:"two", Pool:"wanted", To:ResourceRecoveryTaskRunning})
	if got := sub.Dropped(); got != 1 { t.Fatalf("dropped = %d, want 1", got) }
	select {
	case event := <-sub.Events:
		if event.TaskID != "one" { t.Fatalf("received unexpected event: %+v", event) }
	default:
		t.Fatal("expected first matching event")
	}
}

func TestResourceRecoveryTaskEventSubscriptionCloseIsIdempotent(t *testing.T) {
	dispatcher := NewResourceRecoveryTaskEventDispatcher()
	sub, err := dispatcher.Subscribe(ResourceRecoveryTaskEventFilter{}, 1)
	if err != nil { t.Fatal(err) }
	sub.Close()
	sub.Close()
	dispatcher.Publish(ResourceRecoveryTaskEvent{TaskID:"after-close"})
	select {
	case _, ok := <-sub.Events:
		if ok { t.Fatal("received event after subscription close") }
	default:
		t.Fatal("subscription channel should be closed")
	}
}

func TestResourceRecoverySchedulerLiveTaskEventSubscription(t *testing.T) {
	scheduler, err := NewResourceRecoveryScheduler(NewResourceManager(), ResourceRecoverySchedulerConfig{
		Workers:1,
		Executors:map[string]ResourceRecoveryExecutor{
			"echo":func(ctx context.Context, task ResourceRecoveryTaskRecord) ([]byte,error) { return append([]byte(nil), task.Payload...), nil },
		},
	})
	if err != nil { t.Fatal(err) }
	sub, err := scheduler.SubscribeTaskEvents(ResourceRecoveryTaskEventFilter{Pool:"live"}, 8)
	if err != nil { t.Fatal(err) }
	defer sub.Close()
	if err := scheduler.ScheduleWithOptions(context.Background(), "live", "task", ResourceRecoveryTaskOptions{Executor:"echo", Payload:[]byte("x")}); err != nil { t.Fatal(err) }
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := scheduler.Close(ctx); err != nil { t.Fatal(err) }
	var states []ResourceRecoveryTaskState
	for {
		select {
		case event := <-sub.Events:
			if event.TaskID != recoveryTaskID("live","task") { t.Fatalf("unexpected event: %+v", event) }
			states = append(states, event.To)
		default:
			if len(states) < 3 { t.Fatalf("received states %v, want pending/running/succeeded", states) }
			if states[0] != ResourceRecoveryTaskPending || states[len(states)-1] != ResourceRecoveryTaskSucceeded { t.Fatalf("unexpected event lifecycle: %v", states) }
			return
		}
	}
}


func TestMemoryResourceRecoveryTaskStoreConcurrentEventSubscriptions(t *testing.T) {
	store := &MemoryResourceRecoveryTaskStore{}
	const subscribers = 24
	var wg sync.WaitGroup
	errs := make(chan error, subscribers)
	for i := 0; i < subscribers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sub, err := store.SubscribeTaskEvents(ResourceRecoveryTaskEventFilter{}, 1)
			if err != nil { errs <- err; return }
			sub.Close()
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs { t.Error(err) }
}


func TestResourceRecoveryTaskEventSubscriptionNext(t *testing.T) {
	dispatcher := NewResourceRecoveryTaskEventDispatcher()
	sub, err := dispatcher.Subscribe(ResourceRecoveryTaskEventFilter{}, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()

	want := ResourceRecoveryTaskEvent{TaskID: "task-next", To: ResourceRecoveryTaskSucceeded}
	dispatcher.Publish(want)
	got, ok, err := sub.Next(context.Background())
	if err != nil || !ok || got.TaskID != want.TaskID || got.To != want.To {
		t.Fatalf("Next() = (%+v, %v, %v), want event %q", got, ok, err, want.TaskID)
	}

	sub.Close()
	if _, ok, err := sub.Next(context.Background()); err != nil || ok {
		t.Fatalf("Next after Close() = (_, %v, %v), want (_, false, nil)", ok, err)
	}
}

func TestResourceRecoveryTaskEventSubscriptionNextCancellation(t *testing.T) {
	dispatcher := NewResourceRecoveryTaskEventDispatcher()
	sub, err := dispatcher.Subscribe(ResourceRecoveryTaskEventFilter{}, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ok, err := sub.Next(ctx); !errors.Is(err, context.Canceled) || ok {
		t.Fatalf("Next with canceled context = (_, %v, %v), want context.Canceled", ok, err)
	}

	ctx, cancel = context.WithCancel(context.Background())
	cancel()
	dispatcher.Publish(ResourceRecoveryTaskEvent{TaskID: "buffered"})
	if _, ok, err := sub.Next(ctx); !errors.Is(err, context.Canceled) || ok {
		t.Fatalf("Next with canceled context and buffered event = (_, %v, %v), want context.Canceled", ok, err)
	}
}

func TestMemoryResourceRecoveryTaskStoreAtomicReplaySubscription(t *testing.T) {
	store := NewMemoryResourceRecoveryTaskStore()
	ctx := context.Background()
	record := ResourceRecoveryTaskRecord{
		ID: recoveryTaskID("replay", "one"), Pool: "replay", Key: "one",
		State: ResourceRecoveryTaskPending, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if err := store.Save(ctx, record); err != nil { t.Fatal(err) }
	record.State = ResourceRecoveryTaskRunning
	if err := store.Save(ctx, record); err != nil { t.Fatal(err) }

	replay, sub, err := store.SubscribeTaskEventsFrom(ctx, ResourceRecoveryTaskEventFilter{Pool: "replay"}, 1, 4)
	if err != nil { t.Fatal(err) }
	defer sub.Close()
	if len(replay) != 1 || replay[0].Sequence != 2 || replay[0].To != ResourceRecoveryTaskRunning {
		t.Fatalf("replay after sequence 1 = %+v, want only running event", replay)
	}

	record.State = ResourceRecoveryTaskSucceeded
	if err := store.Save(ctx, record); err != nil { t.Fatal(err) }
	select {
	case event := <-sub.Events:
		if event.Sequence != 3 || event.To != ResourceRecoveryTaskSucceeded {
			t.Fatalf("live event = %+v, want sequence 3 succeeded", event)
		}
	default:
		t.Fatal("expected event committed after replay subscription to arrive live")
	}
}

func TestMemoryResourceRecoveryTaskStoreReplaySubscriptionHonorsFiltersAndCancellation(t *testing.T) {
	store := NewMemoryResourceRecoveryTaskStore()
	ctx := context.Background()
	for _, key := range []string{"keep", "skip"} {
		record := ResourceRecoveryTaskRecord{
			ID: recoveryTaskID("filter", key), Pool: "filter", Key: key,
			State: ResourceRecoveryTaskPending, CreatedAt: time.Now(), UpdatedAt: time.Now(),
		}
		if err := store.Save(ctx, record); err != nil { t.Fatal(err) }
	}
	replay, sub, err := store.SubscribeTaskEventsFrom(ctx, ResourceRecoveryTaskEventFilter{Key: "keep"}, 0, 2)
	if err != nil { t.Fatal(err) }
	defer sub.Close()
	if len(replay) != 1 || replay[0].Key != "keep" { t.Fatalf("filtered replay = %+v", replay) }

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := store.SubscribeTaskEventsFrom(canceled, ResourceRecoveryTaskEventFilter{}, 0, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled replay subscription error = %v, want context.Canceled", err)
	}
}
