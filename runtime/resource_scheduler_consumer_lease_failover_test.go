package runtime

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestWaitForConsumerLeaseSessionTakesOverAfterRelease(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryResourceRecoveryTaskEventConsumerLeaseStore()
	first, err := StartResourceRecoveryTaskEventConsumerLeaseSession(ctx, store, "failover", "worker-a", time.Second, 20*time.Millisecond)
	if err != nil { t.Fatal(err) }
	firstGeneration := first.Lease().Generation
	result := make(chan *ResourceRecoveryTaskEventConsumerLeaseSession, 1)
	errs := make(chan error, 1)
	go func() {
		session, err := WaitForResourceRecoveryTaskEventConsumerLeaseSession(ctx, store, "failover", "worker-b", time.Second, 20*time.Millisecond, 5*time.Millisecond)
		if err != nil { errs <- err; return }
		result <- session
	}()
	select {
	case <-time.After(30 * time.Millisecond):
	case <-errs:
		t.Fatal("waiter returned before lease release")
	}
	if err := first.Close(ctx); err != nil { t.Fatalf("release first lease: %v", err) }
	select {
	case second := <-result:
		if second.Lease().Generation != firstGeneration+1 {
			t.Fatalf("takeover generation = %d, want %d", second.Lease().Generation, firstGeneration+1)
		}
		if err := second.Close(ctx); err != nil { t.Fatalf("close second lease: %v", err) }
	case err := <-errs:
		t.Fatalf("waiter failed: %v", err)
	case <-time.After(time.Second):
		t.Fatal("waiter did not take over released lease")
	}
}

func TestWaitForConsumerLeaseSessionTakesOverAfterExpiry(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryResourceRecoveryTaskEventConsumerLeaseStore()
	first, err := store.Acquire(ctx, "failover-expiry", "worker-old", 40*time.Millisecond)
	if err != nil { t.Fatal(err) }
	second, err := WaitForResourceRecoveryTaskEventConsumerLeaseSession(ctx, store, "failover-expiry", "worker-new", time.Second, 20*time.Millisecond, 5*time.Millisecond)
	if err != nil { t.Fatal(err) }
	if second.Lease().Generation != first.Generation+1 {
		t.Fatalf("takeover generation = %d, want %d", second.Lease().Generation, first.Generation+1)
	}
	if err := second.Close(ctx); err != nil { t.Fatal(err) }
}

func TestWaitForConsumerLeaseSessionHonorsCancellation(t *testing.T) {
	store := NewMemoryResourceRecoveryTaskEventConsumerLeaseStore()
	held, err := store.Acquire(context.Background(), "failover-cancel", "worker-a", time.Second)
	if err != nil { t.Fatal(err) }
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = WaitForResourceRecoveryTaskEventConsumerLeaseSession(ctx, store, "failover-cancel", "worker-b", time.Second, 20*time.Millisecond, 5*time.Millisecond)
	if !errors.Is(err, context.Canceled) { t.Fatalf("wait error = %v, want context.Canceled", err) }
	if err := store.Release(context.Background(), held); err != nil { t.Fatal(err) }
}

func TestWaitForConsumerLeaseSessionRejectsInvalidRetryInterval(t *testing.T) {
	store := NewMemoryResourceRecoveryTaskEventConsumerLeaseStore()
	if _, err := WaitForResourceRecoveryTaskEventConsumerLeaseSession(context.Background(), store, "g", "c", time.Second, 0, 0); err == nil {
		t.Fatal("expected zero retry interval to fail")
	}
}
