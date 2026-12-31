package runtime

import (
	"errors"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestFileResourceRecoveryTaskStorePersistsAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "recovery.json")
	store, err := NewFileResourceRecoveryTaskStore(path)
	if err != nil { t.Fatal(err) }
	record := ResourceRecoveryTaskRecord{
		ID: recoveryTaskID("pool", "key"), Pool: "pool", Key: "key",
		State: ResourceRecoveryTaskPending, Attempts: 2,
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(), LastError: "transient",
		LeaseOwner: "scheduler-1", LeaseExpiresAt: time.Now().UTC().Add(time.Minute),
	}
	if err := store.Save(context.Background(), record); err != nil { t.Fatal(err) }
	reopened, err := NewFileResourceRecoveryTaskStore(path)
	if err != nil { t.Fatal(err) }
	got, ok, err := reopened.Get(context.Background(), record.ID)
	if err != nil || !ok { t.Fatalf("Get = (%+v, %v, %v)", got, ok, err) }
	if got.State != record.State || got.Attempts != 2 || got.LastError != "transient" ||
		got.LeaseOwner != record.LeaseOwner || !got.LeaseExpiresAt.Equal(record.LeaseExpiresAt) {
		t.Fatalf("reopened record = %+v", got)
	}
	if gotPath := reopened.Path(); gotPath != path {
		absolute, _ := filepath.Abs(path)
		if gotPath != absolute { t.Fatalf("Path = %q, want %q", gotPath, absolute) }
	}
}

func TestFileResourceRecoveryTaskStoreAtomicUpsertAndSortedList(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tasks.json")
	store, err := NewFileResourceRecoveryTaskStore(path)
	if err != nil { t.Fatal(err) }
	for _, key := range []string{"z", "a", "m"} {
		record := ResourceRecoveryTaskRecord{
			ID: recoveryTaskID("pool", key), Pool: "pool", Key: key,
			State: ResourceRecoveryTaskPending, CreatedAt: time.Now(), UpdatedAt: time.Now(),
		}
		if err := store.Save(context.Background(), record); err != nil { t.Fatal(err) }
	}
	updated := ResourceRecoveryTaskRecord{
		ID: recoveryTaskID("pool", "m"), Pool: "pool", Key: "m",
		State: ResourceRecoveryTaskSucceeded, Attempts: 1, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if err := store.Save(context.Background(), updated); err != nil { t.Fatal(err) }
	list, err := store.List(context.Background())
	if err != nil { t.Fatal(err) }
	if len(list) != 3 { t.Fatalf("List length = %d, want 3", len(list)) }
	if list[0].Key != "a" || list[1].Key != "m" || list[2].Key != "z" {
		t.Fatalf("List order = %q, %q, %q", list[0].Key, list[1].Key, list[2].Key)
	}
	if list[1].State != ResourceRecoveryTaskSucceeded { t.Fatalf("upsert state = %q", list[1].State) }
}

func TestFileResourceRecoveryTaskStoreRejectsCorruptAndUnsupportedFiles(t *testing.T) {
	for _, tc := range []struct{name, content string}{
		{name:"malformed", content:"{not-json"},
		{name:"unsupported-version", content:`{"version":99,"records":[]}`},
		{name:"invalid-record", content:`{"version":1,"records":[{"ID":"wrong","Pool":"p","Key":"k","State":"pending"}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "tasks.json")
			if err := os.WriteFile(path, []byte(tc.content), 0600); err != nil { t.Fatal(err) }
			if _, err := NewFileResourceRecoveryTaskStore(path); err == nil {
				t.Fatal("expected store initialization error")
			}
		})
	}
}

func TestFileResourceRecoveryTaskStoreConcurrentSaves(t *testing.T) {
	store, err := NewFileResourceRecoveryTaskStore(filepath.Join(t.TempDir(), "tasks.json"))
	if err != nil { t.Fatal(err) }
	const count = 12
	var wg sync.WaitGroup
	errs := make(chan error, count)
	for i := 0; i < count; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			key := string(rune('a' + i))
			record := ResourceRecoveryTaskRecord{
				ID: recoveryTaskID("pool", key), Pool: "pool", Key: key,
				State: ResourceRecoveryTaskPending, CreatedAt: time.Now(), UpdatedAt: time.Now(),
			}
			errs <- store.Save(context.Background(), record)
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs { if err != nil { t.Fatal(err) } }
	list, err := store.List(context.Background())
	if err != nil { t.Fatal(err) }
	if len(list) != count { t.Fatalf("records = %d, want %d", len(list), count) }
}

func TestFileResourceRecoveryTaskStoreHonorsCanceledContext(t *testing.T) {
	store, err := NewFileResourceRecoveryTaskStore(filepath.Join(t.TempDir(), "tasks.json"))
	if err != nil { t.Fatal(err) }
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	record := ResourceRecoveryTaskRecord{
		ID: recoveryTaskID("pool", "canceled"), Pool: "pool", Key: "canceled",
		State: ResourceRecoveryTaskPending,
	}
	if err := store.Save(ctx, record); err != context.Canceled {
		t.Fatalf("Save error = %v, want context.Canceled", err)
	}
	if _, err := os.Stat(store.Path()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("store file unexpectedly created, stat error = %v", err)
	}
}

func TestResourceRecoverySchedulerRestoresFromFileStore(t *testing.T) {
	manager := NewResourceManager()
	var cleanupCalls int
	lease, _, err := manager.Acquire(context.Background(), "pool", "durable", func(context.Context) (any, func(context.Context) error, error) {
		return "value", func(context.Context) error {
			cleanupCalls++
			if cleanupCalls == 1 { return fmt.Errorf("simulated initial cleanup failure") }
			return nil
		}, nil
	})
	if err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); err == nil { t.Fatal("expected initial cleanup failure") }
	storePath := filepath.Join(t.TempDir(), "recovery.json")
	store, err := NewFileResourceRecoveryTaskStore(storePath)
	if err != nil { t.Fatal(err) }
	record := ResourceRecoveryTaskRecord{
		ID: recoveryTaskID("pool", "durable"), Pool: "pool", Key: "durable",
		State: ResourceRecoveryTaskRunning, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if err := store.Save(context.Background(), record); err != nil { t.Fatal(err) }
	reopened, err := NewFileResourceRecoveryTaskStore(storePath)
	if err != nil { t.Fatal(err) }
	scheduler, err := NewResourceRecoveryScheduler(manager, ResourceRecoverySchedulerConfig{
		Workers: 1, QueueCapacity: 2, MaxAttempts: 2, Store: reopened,
	})
	if err != nil { t.Fatal(err) }
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := scheduler.Close(ctx); err != nil { t.Fatal(err) }
	final, ok, err := scheduler.Task(context.Background(), "pool", "durable")
	if err != nil || !ok { t.Fatalf("Task = (%+v, %v, %v)", final, ok, err) }
	if final.State != ResourceRecoveryTaskSucceeded {
		t.Fatalf("restored task state = %q, want succeeded", final.State)
	}
}

func TestFileResourceRecoveryTaskStoreRestoresBackupWhenPrimaryMissing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tasks.json")
	store, err := NewFileResourceRecoveryTaskStore(path)
	if err != nil { t.Fatal(err) }
	record := ResourceRecoveryTaskRecord{
		ID: recoveryTaskID("pool", "backup"), Pool: "pool", Key: "backup",
		State: ResourceRecoveryTaskPending, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if err := store.Save(context.Background(), record); err != nil { t.Fatal(err) }
	if err := os.Rename(path, path+".bak"); err != nil { t.Fatal(err) }
	recovered, err := NewFileResourceRecoveryTaskStore(path)
	if err != nil { t.Fatal(err) }
	got, ok, err := recovered.Get(context.Background(), record.ID)
	if err != nil || !ok { t.Fatalf("Get after backup restore = (%+v, %v, %v)", got, ok, err) }
	if got.State != ResourceRecoveryTaskPending { t.Fatalf("restored state = %q", got.State) }
	if _, err := os.Stat(path+".bak"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("backup was not consumed after successful restore, stat error = %v", err)
	}
}

func TestResourceRecoverySchedulerReclaimsExpiredRunningLease(t *testing.T) {
	manager := NewResourceManager()
	var calls int
	lease, _, err := manager.Acquire(context.Background(), "pool", "expired", func(context.Context) (any, func(context.Context) error, error) {
		return "value", func(context.Context) error {
			calls++
			if calls == 1 { return fmt.Errorf("initial failure") }
			return nil
		}, nil
	})
	if err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); err == nil { t.Fatal("expected initial cleanup failure") }
	store := NewMemoryResourceRecoveryTaskStore()
	record := ResourceRecoveryTaskRecord{
		ID: recoveryTaskID("pool", "expired"), Pool: "pool", Key: "expired",
		State: ResourceRecoveryTaskRunning, Attempts: 1,
		CreatedAt: time.Now().Add(-time.Minute), UpdatedAt: time.Now().Add(-time.Minute),
		LeaseOwner: "dead-process", LeaseExpiresAt: time.Now().Add(-time.Second),
	}
	if err := store.Save(context.Background(), record); err != nil { t.Fatal(err) }
	scheduler, err := NewResourceRecoveryScheduler(manager, ResourceRecoverySchedulerConfig{
		Workers: 1, QueueCapacity: 2, MaxAttempts: 3, Store: store,
		LeaseDuration: 100 * time.Millisecond,
	})
	if err != nil { t.Fatal(err) }
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := scheduler.Close(ctx); err != nil { t.Fatal(err) }
	got, ok, err := scheduler.Task(context.Background(), "pool", "expired")
	if err != nil || !ok { t.Fatalf("Task = (%+v, %v, %v)", got, ok, err) }
	if got.State != ResourceRecoveryTaskSucceeded || !got.LeaseExpiresAt.IsZero() || got.LeaseOwner != "" {
		t.Fatalf("expired lease was not reclaimed and cleared: %+v", got)
	}
}

func TestResourceRecoverySchedulerDoesNotStealActiveLease(t *testing.T) {
	manager := NewResourceManager()
	store := NewMemoryResourceRecoveryTaskStore()
	record := ResourceRecoveryTaskRecord{
		ID: recoveryTaskID("pool", "active"), Pool: "pool", Key: "active",
		State: ResourceRecoveryTaskRunning, Attempts: 1,
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
		LeaseOwner: "another-scheduler", LeaseExpiresAt: time.Now().Add(time.Minute),
	}
	if err := store.Save(context.Background(), record); err != nil { t.Fatal(err) }
	_, err := NewResourceRecoveryScheduler(manager, ResourceRecoverySchedulerConfig{
		Workers: 1, QueueCapacity: 2, Store: store, LeaseDuration: time.Minute,
	})
	if err == nil { t.Fatal("expected active lease to prevent second scheduler startup") }
	got, ok, err := store.Get(context.Background(), record.ID)
	if err != nil || !ok { t.Fatalf("Get = (%+v, %v, %v)", got, ok, err) }
	if got.LeaseOwner != record.LeaseOwner || !got.LeaseExpiresAt.Equal(record.LeaseExpiresAt) || got.State != ResourceRecoveryTaskRunning {
		t.Fatalf("active lease was modified: %+v", got)
	}
}

func TestResourceRecoverySchedulerEnforcesTaskTimeoutAndRenewsLease(t *testing.T) {
	manager := NewResourceManager()
	var calls int
	lease, _, err := manager.Acquire(context.Background(), "pool", "timeout", func(context.Context) (any, func(context.Context) error, error) {
		return "value", func(ctx context.Context) error {
			calls++
			if calls == 1 { return fmt.Errorf("initial failure") }
			select {
			case <-time.After(150 * time.Millisecond):
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}, nil
	})
	if err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); err == nil { t.Fatal("expected initial cleanup failure") }
	store := NewMemoryResourceRecoveryTaskStore()
	scheduler, err := NewResourceRecoveryScheduler(manager, ResourceRecoverySchedulerConfig{
		Workers: 1, QueueCapacity: 2, MaxAttempts: 2, Store: store,
		LeaseDuration: 30 * time.Millisecond, TaskTimeout: 500 * time.Millisecond,
	})
	if err != nil { t.Fatal(err) }
	if err := scheduler.Schedule("pool", "timeout"); err != nil { t.Fatal(err) }
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := scheduler.Close(ctx); err != nil { t.Fatal(err) }
	got, ok, err := scheduler.Task(context.Background(), "pool", "timeout")
	if err != nil || !ok { t.Fatalf("Task = (%+v, %v, %v)", got, ok, err) }
	if got.State != ResourceRecoveryTaskSucceeded || got.Attempts != 1 {
		t.Fatalf("task did not complete under renewed lease: %+v", got)
	}
}

func TestResourceRecoverySchedulerTaskTimeoutCancelsCleanup(t *testing.T) {
	manager := NewResourceManager()
	var calls int
	lease, _, err := manager.Acquire(context.Background(), "pool", "deadline", func(context.Context) (any, func(context.Context) error, error) {
		return "value", func(ctx context.Context) error {
			calls++
			if calls == 1 { return fmt.Errorf("initial failure") }
			<-ctx.Done()
			return ctx.Err()
		}, nil
	})
	if err != nil { t.Fatal(err) }
	if err := lease.Release(context.Background()); err == nil { t.Fatal("expected initial cleanup failure") }
	store := NewMemoryResourceRecoveryTaskStore()
	scheduler, err := NewResourceRecoveryScheduler(manager, ResourceRecoverySchedulerConfig{
		Workers: 1, QueueCapacity: 2, MaxAttempts: 3, Store: store,
		LeaseDuration: 100 * time.Millisecond, TaskTimeout: 20 * time.Millisecond,
	})
	if err != nil { t.Fatal(err) }
	if err := scheduler.Schedule("pool", "deadline"); err != nil { t.Fatal(err) }
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := scheduler.Close(ctx); err != nil { t.Fatal(err) }
	got, ok, err := scheduler.Task(context.Background(), "pool", "deadline")
	if err != nil || !ok { t.Fatalf("Task = (%+v, %v, %v)", got, ok, err) }
	if got.State != ResourceRecoveryTaskTimedOut || got.LastError == "" || !got.LeaseExpiresAt.IsZero() {
		t.Fatalf("timed-out task state = %+v", got)
	}
	if stats := scheduler.Stats(); stats.TimedOut != 1 || stats.Canceled != 0 {
		t.Fatalf("timeout statistics = %+v", stats)
	}
}

func TestFileResourceRecoveryTaskStorePersistsTimedOutState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "timed-out.json")
	store, err := NewFileResourceRecoveryTaskStore(path)
	if err != nil { t.Fatal(err) }
	record := ResourceRecoveryTaskRecord{
		ID: recoveryTaskID("pool", "timeout"), Pool: "pool", Key: "timeout",
		State: ResourceRecoveryTaskTimedOut, Attempts: 1,
		CreatedAt: time.Now(), UpdatedAt: time.Now(), LastError: "deadline exceeded",
	}
	if err := store.Save(context.Background(), record); err != nil { t.Fatal(err) }
	reopened, err := NewFileResourceRecoveryTaskStore(path)
	if err != nil { t.Fatal(err) }
	got, ok, err := reopened.Get(context.Background(), record.ID)
	if err != nil || !ok { t.Fatalf("Get = (%+v, %v, %v)", got, ok, err) }
	if got.State != ResourceRecoveryTaskTimedOut { t.Fatalf("state = %q", got.State) }
}


func TestFileResourceRecoveryTaskStoreDeletePersistsAndIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "delete.json")
	store, err := NewFileResourceRecoveryTaskStore(path)
	if err != nil { t.Fatal(err) }
	record := ResourceRecoveryTaskRecord{
		ID: recoveryTaskID("pool", "remove"), Pool: "pool", Key: "remove",
		State: ResourceRecoveryTaskSucceeded, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if err := store.Save(context.Background(), record); err != nil { t.Fatal(err) }
	if err := store.Delete(context.Background(), record.ID); err != nil { t.Fatal(err) }
	if err := store.Delete(context.Background(), record.ID); err != nil { t.Fatalf("second Delete should be idempotent: %v", err) }
	reopened, err := NewFileResourceRecoveryTaskStore(path)
	if err != nil { t.Fatal(err) }
	if _, ok, err := reopened.Get(context.Background(), record.ID); err != nil || ok {
		t.Fatalf("deleted record after reopen = (ok=%v, err=%v), want absent", ok, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := reopened.Delete(ctx, record.ID); err != context.Canceled {
		t.Fatalf("Delete with canceled context = %v, want context.Canceled", err)
	}
}


func TestFileResourceRecoveryTaskStorePersistsAndDetachesDependencies(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dependencies.json")
	store, err := NewFileResourceRecoveryTaskStore(path)
	if err != nil { t.Fatal(err) }
	record := ResourceRecoveryTaskRecord{
		ID: recoveryTaskID("pool", "child"), Pool: "pool", Key: "child",
		State: ResourceRecoveryTaskPending, Priority: 7,
		DependsOn: []string{recoveryTaskID("pool", "root")},
		History: []ResourceRecoveryAttemptRecord{{Number: 1, State: ResourceRecoveryTaskFailed, Error: "transient"}},
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if err := store.Save(context.Background(), record); err != nil { t.Fatal(err) }
	record.DependsOn[0] = "mutated-input"
	record.History[0].Number = 99
	got, ok, err := store.Get(context.Background(), record.ID)
	if err != nil || !ok { t.Fatalf("Get = (%+v, %v, %v)", got, ok, err) }
	if got.Priority != 7 || got.DependsOn[0] != recoveryTaskID("pool", "root") || got.History[0].Number != 1 {
		t.Fatalf("stored scheduling metadata = %+v", got)
	}
	got.DependsOn[0] = "mutated-output"
	listed, err := store.List(context.Background())
	if err != nil { t.Fatal(err) }
	if listed[0].DependsOn[0] != recoveryTaskID("pool", "root") {
		t.Fatalf("file store returned a shared dependency slice: %+v", listed[0])
	}
	reopened, err := NewFileResourceRecoveryTaskStore(path)
	if err != nil { t.Fatal(err) }
	restored, ok, err := reopened.Get(context.Background(), record.ID)
	if err != nil || !ok { t.Fatalf("reopened Get = (%+v, %v, %v)", restored, ok, err) }
	if restored.Priority != 7 || restored.DependsOn[0] != recoveryTaskID("pool", "root") || restored.History[0].Number != 1 {
		t.Fatalf("reopened scheduling metadata = %+v", restored)
	}
}


func TestFileResourceRecoveryTaskStorePersistsExecutorPayloadAndResult(t *testing.T) {
	path := filepath.Join(t.TempDir(), "executor.json")
	store, err := NewFileResourceRecoveryTaskStore(path)
	if err != nil { t.Fatal(err) }
	record := ResourceRecoveryTaskRecord{
		ID:recoveryTaskID("executor","persist"), Pool:"executor", Key:"persist",
		State:ResourceRecoveryTaskSucceeded, Executor:"render",
		Payload:[]byte("input"), Result:[]byte("output"),
		CreatedAt:time.Now(), UpdatedAt:time.Now(),
	}
	if err := store.Save(context.Background(), record); err != nil { t.Fatal(err) }
	record.Payload[0] = 'X'
	record.Result[0] = 'Y'
	reopened, err := NewFileResourceRecoveryTaskStore(path)
	if err != nil { t.Fatal(err) }
	got, ok, err := reopened.Get(context.Background(), record.ID)
	if err != nil || !ok { t.Fatalf("Get = (%+v, %v, %v)", got, ok, err) }
	if got.Executor != "render" || string(got.Payload) != "input" || string(got.Result) != "output" {
		t.Fatalf("executor metadata did not survive reopen: %+v", got)
	}
}


func TestFileResourceRecoveryTaskStorePersistsStateEventsAndRejectsInvalidTransition(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.json")
	store, err := NewFileResourceRecoveryTaskStore(path)
	if err != nil { t.Fatal(err) }
	record := ResourceRecoveryTaskRecord{ID:recoveryTaskID("audit","task"), Pool:"audit", Key:"task", State:ResourceRecoveryTaskPending, CreatedAt:time.Now(), UpdatedAt:time.Now()}
	if err := store.Save(context.Background(), record); err != nil { t.Fatal(err) }
	record.State = ResourceRecoveryTaskRunning
	if err := store.Save(context.Background(), record); err != nil { t.Fatal(err) }
	record.State = ResourceRecoveryTaskSucceeded
	if err := store.Save(context.Background(), record); err != nil { t.Fatal(err) }
	record.State = ResourceRecoveryTaskCanceled
	if err := store.Save(context.Background(), record); err == nil { t.Fatal("expected terminal state transition to be rejected") }
	reopened, err := NewFileResourceRecoveryTaskStore(path)
	if err != nil { t.Fatal(err) }
	events, err := reopened.ListEvents(context.Background(), record.ID)
	if err != nil { t.Fatal(err) }
	if len(events) != 3 { t.Fatalf("event count = %d, want 3: %+v", len(events), events) }
	if events[0].To != ResourceRecoveryTaskPending || events[1].To != ResourceRecoveryTaskRunning || events[2].To != ResourceRecoveryTaskSucceeded { t.Fatalf("unexpected persisted event sequence: %+v", events) }
}


func TestFileResourceRecoveryTaskStorePublishesOnlyCommittedEvents(t *testing.T) {
	path := filepath.Join(t.TempDir(), "subscribed.json")
	store, err := NewFileResourceRecoveryTaskStore(path)
	if err != nil { t.Fatal(err) }
	sub, err := store.SubscribeTaskEvents(ResourceRecoveryTaskEventFilter{Key:"selected"}, 2)
	if err != nil { t.Fatal(err) }
	defer sub.Close()
	record := ResourceRecoveryTaskRecord{ID:recoveryTaskID("pool","selected"), Pool:"pool", Key:"selected", State:ResourceRecoveryTaskPending, CreatedAt:time.Now(), UpdatedAt:time.Now()}
	if err := store.Save(context.Background(), record); err != nil { t.Fatal(err) }
	record.State = ResourceRecoveryTaskRunning
	if err := store.Save(context.Background(), record); err != nil { t.Fatal(err) }
	if got := sub.Dropped(); got != 0 { t.Fatalf("unexpected dropped events: %d", got) }
	for _, want := range []ResourceRecoveryTaskState{ResourceRecoveryTaskPending, ResourceRecoveryTaskRunning} {
		select {
		case event := <-sub.Events:
			if event.To != want { t.Fatalf("event state = %q, want %q", event.To, want) }
		default:
			t.Fatalf("missing committed event for state %q", want)
		}
	}
}

func TestFileResourceRecoveryTaskStoreAtomicReplaySubscription(t *testing.T) {
	path := filepath.Join(t.TempDir(), "replay.json")
	store, err := NewFileResourceRecoveryTaskStore(path)
	if err != nil { t.Fatal(err) }
	ctx := context.Background()
	record := ResourceRecoveryTaskRecord{
		ID: recoveryTaskID("file-replay", "task"), Pool: "file-replay", Key: "task",
		State: ResourceRecoveryTaskPending, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if err := store.Save(ctx, record); err != nil { t.Fatal(err) }
	record.State = ResourceRecoveryTaskRunning
	if err := store.Save(ctx, record); err != nil { t.Fatal(err) }

	replay, sub, err := store.SubscribeTaskEventsFrom(ctx, ResourceRecoveryTaskEventFilter{TaskID: record.ID}, 0, 4)
	if err != nil { t.Fatal(err) }
	defer sub.Close()
	if len(replay) != 2 || replay[0].Sequence != 1 || replay[1].Sequence != 2 {
		t.Fatalf("file replay = %+v, want sequences 1 and 2", replay)
	}
	record.State = ResourceRecoveryTaskSucceeded
	if err := store.Save(ctx, record); err != nil { t.Fatal(err) }
	select {
	case event := <-sub.Events:
		if event.Sequence != 3 || event.To != ResourceRecoveryTaskSucceeded {
			t.Fatalf("file live event = %+v, want sequence 3 succeeded", event)
		}
	default:
		t.Fatal("expected committed file event after replay handoff")
	}

	reopened, err := NewFileResourceRecoveryTaskStore(path)
	if err != nil { t.Fatal(err) }
	events, err := reopened.ListEvents(ctx, "")
	if err != nil { t.Fatal(err) }
	if len(events) != 3 || events[2].Sequence != 3 {
		t.Fatalf("persisted event history = %+v, want continuous sequence 1..3", events)
	}
}
