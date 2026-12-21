package runtime

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestConsumerLeaseSessionRenewsAndReleases(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryResourceRecoveryTaskEventConsumerLeaseStore()
	session, err := StartResourceRecoveryTaskEventConsumerLeaseSession(ctx, store, "heartbeat", "worker-a", 120*time.Millisecond, 15*time.Millisecond)
	if err != nil { t.Fatal(err) }
	initial := session.Lease()
	select {
	case <-time.After(55 * time.Millisecond):
	case <-session.Done():
		t.Fatal("heartbeat session stopped unexpectedly")
	}
	renewed := session.Lease()
	if !renewed.ExpiresAt.After(initial.ExpiresAt) { t.Fatalf("lease was not renewed: before=%s after=%s", initial.ExpiresAt, renewed.ExpiresAt) }
	if err := session.Close(ctx); err != nil { t.Fatalf("Close: %v", err) }
	if _, err := store.Acquire(ctx, "heartbeat", "worker-b", time.Minute); err != nil { t.Fatalf("acquire after close: %v", err) }
}

func TestConsumerLeaseSessionSignalsLeaseLoss(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryResourceRecoveryTaskEventConsumerLeaseStore()
	session, err := StartResourceRecoveryTaskEventConsumerLeaseSession(ctx, store, "heartbeat-loss", "worker-a", time.Second, 15*time.Millisecond)
	if err != nil { t.Fatal(err) }
	if err := store.Release(ctx, session.Lease()); err != nil { t.Fatal(err) }
	select {
	case err := <-session.Lost():
		if !errors.Is(err, ErrResourceRecoveryConsumerLeaseLost) { t.Fatalf("Lost error = %v", err) }
	case <-time.After(time.Second):
		t.Fatal("lease loss was not reported")
	}
	select {
	case <-session.Done():
	case <-time.After(time.Second):
		t.Fatal("heartbeat did not stop after lease loss")
	}
	if err := session.Close(ctx); !errors.Is(err, ErrResourceRecoveryConsumerLeaseLost) { t.Fatalf("Close after loss = %v", err) }
}

func TestConsumerLeaseSessionValidatesHeartbeatInterval(t *testing.T) {
	store := NewMemoryResourceRecoveryTaskEventConsumerLeaseStore()
	if _, err := StartResourceRecoveryTaskEventConsumerLeaseSession(context.Background(), store, "g", "c", time.Second, time.Second); err == nil {
		t.Fatal("expected heartbeat interval >= TTL to fail")
	}
	if _, err := StartResourceRecoveryTaskEventConsumerLeaseSession(context.Background(), store, "g", "c", time.Second, -time.Millisecond); err == nil {
		t.Fatal("expected negative heartbeat interval to fail")
	}
}

func TestConsumerLeaseSessionShutdownIsNotReportedAsLeaseLoss(t *testing.T) {
	parent, cancel := context.WithCancel(context.Background())
	store := NewMemoryResourceRecoveryTaskEventConsumerLeaseStore()
	session, err := StartResourceRecoveryTaskEventConsumerLeaseSession(parent, store, "heartbeat-shutdown", "worker-a", time.Second, 10*time.Millisecond)
	if err != nil { t.Fatal(err) }
	cancel()
	select {
	case <-session.Done():
	case <-time.After(time.Second):
		t.Fatal("heartbeat did not stop after parent cancellation")
	}
	if err := session.Close(context.Background()); err != nil { t.Fatalf("Close after parent cancellation: %v", err) }
	select {
	case err, ok := <-session.Lost():
		if ok && err != nil { t.Fatalf("normal shutdown reported lease loss: %v", err) }
	case <-time.After(time.Second):
		t.Fatal("lease loss channel did not close")
	}
	if _, err := store.Acquire(context.Background(), "heartbeat-shutdown", "worker-b", time.Minute); err != nil {
		t.Fatalf("acquire after shutdown cleanup: %v", err)
	}
}

func TestConsumerLeaseSessionRetriesReleaseAfterCanceledCloseContext(t *testing.T) {
	store:=NewMemoryResourceRecoveryTaskEventConsumerLeaseStore()
	ctx:=context.Background()
	session,err:=StartResourceRecoveryTaskEventConsumerLeaseSession(ctx,store,"close-retry","worker-a",time.Second,20*time.Millisecond)
	if err!=nil { t.Fatal(err) }
	canceled,cancel:=context.WithCancel(ctx)
	cancel()
	if err:=session.Close(canceled); !errors.Is(err,context.Canceled) {
		t.Fatalf("first Close error=%v, want context.Canceled",err)
	}
	if _,err:=store.Acquire(ctx,"close-retry","worker-b",time.Second); !errors.Is(err,ErrResourceRecoveryConsumerLeaseHeld) {
		t.Fatalf("lease should remain held until cleanup retry, got %v",err)
	}
	if err:=session.Close(ctx); err!=nil { t.Fatalf("retry Close: %v",err) }
	if _,err:=store.Acquire(ctx,"close-retry","worker-b",time.Second); err!=nil {
		t.Fatalf("acquire after successful cleanup retry: %v",err)
	}
	if err:=session.Close(ctx); err!=nil { t.Fatalf("idempotent Close: %v",err) }
}


type cancelAfterLeaseAcquireStore struct {
	ResourceRecoveryTaskEventConsumerLeaseStore
	cancel context.CancelFunc
}

func (s cancelAfterLeaseAcquireStore) Acquire(ctx context.Context, groupID, consumerID string, ttl time.Duration) (ResourceRecoveryTaskEventConsumerLease, error) {
	lease, err := s.ResourceRecoveryTaskEventConsumerLeaseStore.Acquire(ctx, groupID, consumerID, ttl)
	if err == nil { s.cancel() }
	return lease, err
}

func TestConsumerLeaseSessionStartupCancellationReleasesAcquiredLease(t *testing.T) {
	base := NewMemoryResourceRecoveryTaskEventConsumerLeaseStore()
	ctx, cancel := context.WithCancel(context.Background())
	store := cancelAfterLeaseAcquireStore{ResourceRecoveryTaskEventConsumerLeaseStore: base, cancel: cancel}

	if _, err := StartResourceRecoveryTaskEventConsumerLeaseSession(ctx, store, "startup-cancel", "worker-a", time.Minute, time.Second); !errors.Is(err, context.Canceled) {
		t.Fatalf("session startup error = %v, want context.Canceled", err)
	}
	lease, err := base.Acquire(context.Background(), "startup-cancel", "worker-b", time.Minute)
	if err != nil {
		t.Fatalf("startup cancellation stranded the acquired lease: %v", err)
	}
	if lease.Generation != 2 {
		t.Fatalf("replacement generation = %d, want 2", lease.Generation)
	}
}
