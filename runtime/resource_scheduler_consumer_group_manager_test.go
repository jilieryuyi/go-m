package runtime

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestConsumerGroupManagerLifecycle(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryResourceRecoveryTaskEventConsumerLeaseStore()
	manager, err := NewResourceRecoveryTaskEventConsumerGroupManager(store)
	if err != nil { t.Fatal(err) }
	session, err := manager.Start(ctx, "group-a", "worker-a", time.Second, 20*time.Millisecond, 5*time.Millisecond)
	if err != nil { t.Fatal(err) }
	if got, ok := manager.Session("group-a"); !ok || got != session { t.Fatal("managed session not discoverable") }
	if groups := manager.Groups(); len(groups) != 1 || groups[0] != "group-a" { t.Fatalf("Groups = %v", groups) }
	if _, err := manager.Start(ctx, "group-a", "worker-b", time.Second, 20*time.Millisecond, 5*time.Millisecond); !errors.Is(err, ErrResourceRecoveryConsumerLeaseHeld) {
		t.Fatalf("duplicate Start error = %v", err)
	}
	if err := manager.Stop(ctx, "group-a"); err != nil { t.Fatal(err) }
	if _, ok := manager.Session("group-a"); ok { t.Fatal("session still registered after Stop") }
	if _, err := store.Acquire(ctx, "group-a", "worker-b", time.Second); err != nil { t.Fatalf("lease not released: %v", err) }
	if err := manager.Close(ctx); err != nil { t.Fatal(err) }
	if _, err := manager.Start(ctx, "group-b", "worker-c", time.Second, 20*time.Millisecond, 5*time.Millisecond); err == nil {
		t.Fatal("Start succeeded after manager Close")
	}
}

func TestConsumerGroupManagerConcurrentStartIsSerialized(t *testing.T) {
	store := NewMemoryResourceRecoveryTaskEventConsumerLeaseStore()
	manager, err := NewResourceRecoveryTaskEventConsumerGroupManager(store)
	if err != nil { t.Fatal(err) }
	defer manager.Close(context.Background())

	const workers = 12
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := manager.Start(context.Background(), "shared", "worker", time.Second, 20*time.Millisecond, 5*time.Millisecond)
			if err == nil {
				mu.Lock()
				successes++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if successes != 1 { t.Fatalf("successful starts = %d, want exactly one", successes) }
}

func TestConsumerGroupManagerCloseDuringStart(t *testing.T) {
	store := NewMemoryResourceRecoveryTaskEventConsumerLeaseStore()
	manager, err := NewResourceRecoveryTaskEventConsumerGroupManager(store)
	if err != nil { t.Fatal(err) }
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := manager.Start(ctx, "closed-start", "worker", time.Second, 20*time.Millisecond, 5*time.Millisecond); !errors.Is(err, context.Canceled) {
		t.Fatalf("Start error = %v, want context.Canceled", err)
	}
	if err := manager.Close(context.Background()); err != nil { t.Fatal(err) }
}

func TestConsumerGroupManagerCloseCancelsPendingStart(t *testing.T) {
	store := NewMemoryResourceRecoveryTaskEventConsumerLeaseStore()
	held, err := store.Acquire(context.Background(), "pending", "external-worker", time.Second)
	if err != nil { t.Fatal(err) }
	manager, err := NewResourceRecoveryTaskEventConsumerGroupManager(store)
	if err != nil { t.Fatal(err) }
	startErr := make(chan error, 1)
	go func() {
		_, err := manager.Start(context.Background(), "pending", "manager-worker", time.Second, 20*time.Millisecond, 5*time.Millisecond)
		startErr <- err
	}()
	time.Sleep(20 * time.Millisecond)
	if err := manager.Close(context.Background()); err != nil { t.Fatal(err) }
	select {
	case err := <-startErr:
		if err == nil { t.Fatal("pending Start unexpectedly succeeded") }
	case <-time.After(time.Second):
		t.Fatal("pending Start was not canceled by manager Close")
	}
	if err := store.Release(context.Background(), held); err != nil { t.Fatal(err) }
}

func TestConsumerGroupManagerSessionOutlivesStartContext(t *testing.T) {
	store := NewMemoryResourceRecoveryTaskEventConsumerLeaseStore()
	manager, err := NewResourceRecoveryTaskEventConsumerGroupManager(store)
	if err != nil { t.Fatal(err) }
	startCtx, cancel := context.WithCancel(context.Background())
	session, err := manager.Start(startCtx, "manager-context", "worker-a", time.Second, 15*time.Millisecond, 5*time.Millisecond)
	if err != nil { t.Fatal(err) }
	cancel()
	select {
	case <-session.Done():
		t.Fatal("managed session stopped when acquisition context was canceled")
	case <-time.After(40 * time.Millisecond):
	}
	if err := manager.Close(context.Background()); err != nil { t.Fatal(err) }
	select {
	case <-session.Done():
	case <-time.After(time.Second):
		t.Fatal("managed session did not stop when manager closed")
	}
}
