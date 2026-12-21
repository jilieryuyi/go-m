package runtime

import (
	"context"
	"testing"
	"sync"
	"time"
)

func TestCoordinationHandoffV2RecoveryAtomicallyReplacesExpiredLeaseAndOwner(t *testing.T) {
	ctx := context.Background()
	store, group, leases, owners := newV2HandoffFixture(t)
	now := time.Now()
	snapshot, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	expired := snapshot.Leases["g"]["a"]
	untouchedLease := snapshot.Leases["g"]["b"]
	expired.ExpiresAt = now.Add(-time.Minute)
	expired.UpdatedAt = now.Add(-2*time.Minute)
	snapshot.Leases["g"]["a"] = expired
	snapshot.Revision++
	if err := store.CompareAndSwap(ctx, snapshot.Revision-1, snapshot); err != nil { t.Fatal(err) }

	oldOwnerToken := owners[0]
	leases["a"] = ResourceRecoveryTaskEventConsumerLease{
		GroupID: "g", ConsumerID: "a", Generation: 2,
		ExpiresAt: now.Add(time.Hour), UpdatedAt: now,
	}
	owners[0].LeaseGeneration = 2
	handoff, err := NewResourceRecoveryTaskConsumerCoordinationHandoffStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := handoff.CommitRecoveryHandoff(ctx, 2, group, leases, owners); err != nil {
		t.Fatalf("recovery handoff failed: %v", err)
	}
	got, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if got.Revision != 3 || got.Leases["g"]["a"].Generation != 2 || len(got.Owners) != 2 {
		t.Fatalf("recovery handoff result = revision %d, lease %+v, owners %d", got.Revision, got.Leases["g"]["a"], len(got.Owners))
	}
	if got.Leases["g"]["b"] != untouchedLease {
		t.Fatalf("recovery handoff changed an unrelated lease: got %+v, want %+v", got.Leases["g"]["b"], untouchedLease)
	}
	ownership, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := ownership.CommitFenced(ctx, oldOwnerToken, "stale-after-recovery", []byte("must fail")); err == nil {
		t.Fatal("pre-recovery owner committed after lease generation takeover")
	}
	if err := ownership.CommitFenced(ctx, owners[0], "recovered-effect", []byte("ok")); err != nil {
		t.Fatalf("recovered owner could not commit: %v", err)
	}
}

func TestCoordinationHandoffV2RecoveryRejectsLiveLeaseGenerationBump(t *testing.T) {
	ctx := context.Background()
	store, group, leases, owners := newV2HandoffFixture(t)
	leases["a"] = ResourceRecoveryTaskEventConsumerLease{
		GroupID: "g", ConsumerID: "a", Generation: 2,
		ExpiresAt: time.Now().Add(time.Hour), UpdatedAt: time.Now().Add(time.Second),
	}
	owners[0].LeaseGeneration = 2
	handoff, _ := NewResourceRecoveryTaskConsumerCoordinationHandoffStoreV2(store)
	if err := handoff.CommitRecoveryHandoff(ctx, 1, group, leases, owners); err == nil {
		t.Fatal("recovery handoff accepted generation bump over a live predecessor")
	}
	snapshot, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if snapshot.Revision != 1 { t.Fatal("rejected recovery handoff mutated snapshot") }
}

func TestCoordinationHandoffV2RecoveryConcurrentTakeoverHasSingleWinner(t *testing.T) {
	ctx := context.Background()
	store, group, leases, owners := newV2HandoffFixture(t)
	now := time.Now()

	// Persist an expired predecessor before starting competing coordinators.
	snapshot, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	expired := snapshot.Leases["g"]["a"]
	expired.ExpiresAt = now.Add(-time.Minute)
	expired.UpdatedAt = now.Add(-2 * time.Minute)
	snapshot.Leases["g"]["a"] = expired
	snapshot.Revision++
	if err := store.CompareAndSwap(ctx, snapshot.Revision-1, snapshot); err != nil {
		t.Fatal(err)
	}

	leases["a"] = ResourceRecoveryTaskEventConsumerLease{
		GroupID: "g", ConsumerID: "a", Generation: 2,
		ExpiresAt: now.Add(time.Hour), UpdatedAt: now,
	}
	owners[0].LeaseGeneration = 2

	// Both independent handoff adapters target the same aggregate revision.
	first, err := NewResourceRecoveryTaskConsumerCoordinationHandoffStoreV2(store)
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewResourceRecoveryTaskConsumerCoordinationHandoffStoreV2(store)
	if err != nil {
		t.Fatal(err)
	}

	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for _, handoff := range []*ResourceRecoveryTaskConsumerCoordinationHandoffStoreV2{first, second} {
		wg.Add(1)
		go func(h *ResourceRecoveryTaskConsumerCoordinationHandoffStoreV2) {
			defer wg.Done()
			<-start
			results <- h.CommitRecoveryHandoff(ctx, 2, group, leases, owners)
		}(handoff)
	}
	close(start)
	wg.Wait()
	close(results)

	successes := 0
	for err := range results {
		if err == nil {
			successes++
		}
	}
	if successes != 1 {
		t.Fatalf("concurrent recovery successes = %d, want exactly one", successes)
	}

	got, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.Revision != 3 {
		t.Fatalf("aggregate revision = %d, want 3", got.Revision)
	}
	if got.Leases["g"]["a"].Generation != 2 {
		t.Fatalf("recovered lease generation = %d, want exactly 2", got.Leases["g"]["a"].Generation)
	}
	if len(got.Owners) != len(owners) {
		t.Fatalf("owner count = %d, want %d", len(got.Owners), len(owners))
	}
	if err := ValidateResourceRecoveryTaskConsumerCoordinationSnapshotV2(got); err != nil {
		t.Fatalf("concurrent recovery produced invalid snapshot: %v", err)
	}
}

func TestCoordinationHandoffV2RecoveryUsesSingleInjectedTimeBoundary(t *testing.T) {
	for _, tc := range []struct {
		name          string
		predecessorExpiry func(time.Time) time.Time
		wantSuccess   bool
	}{
		{
			name: "expiry exactly at transaction time is expired",
			predecessorExpiry: func(now time.Time) time.Time { return now },
			wantSuccess: true,
		},
		{
			name: "expiry one nanosecond after transaction time is live",
			predecessorExpiry: func(now time.Time) time.Time { return now.Add(time.Nanosecond) },
			wantSuccess: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			store, group, leases, owners := newV2HandoffFixture(t)
			transactionTime := time.Now().Add(10 * time.Minute)

			snapshot, err := store.Load(ctx)
			if err != nil {
				t.Fatal(err)
			}
			predecessor := snapshot.Leases["g"]["a"]
			predecessor.ExpiresAt = tc.predecessorExpiry(transactionTime)
			predecessor.UpdatedAt = transactionTime.Add(-time.Minute)
			snapshot.Leases["g"]["a"] = predecessor
			snapshot.Revision++
			if err := store.CompareAndSwap(ctx, snapshot.Revision-1, snapshot); err != nil {
				t.Fatal(err)
			}

			leases["a"] = ResourceRecoveryTaskEventConsumerLease{
				GroupID: "g", ConsumerID: "a", Generation: predecessor.Generation + 1,
				ExpiresAt: transactionTime.Add(time.Hour), UpdatedAt: transactionTime,
			}
			owners[0].LeaseGeneration = predecessor.Generation + 1

			handoff, err := NewResourceRecoveryTaskConsumerCoordinationHandoffStoreV2(store)
			if err != nil {
				t.Fatal(err)
			}
			handoff.now = func() time.Time { return transactionTime }
			err = handoff.CommitRecoveryHandoff(ctx, snapshot.Revision, group, leases, owners)
			if tc.wantSuccess && err != nil {
				t.Fatalf("handoff at exact expiry boundary failed: %v", err)
			}
			if !tc.wantSuccess && err == nil {
				t.Fatal("handoff accepted a predecessor that expires after transaction time")
			}
		})
	}
}


func TestCoordinationHandoffV2RecoveryRejectsLeaseGenerationOverflow(t *testing.T) {
	ctx := context.Background()
	store, group, leases, owners := newV2HandoffFixture(t)
	snapshot, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	expired := snapshot.Leases["g"]["a"]
	expired.Generation = ^uint64(0)
	expired.ExpiresAt = time.Now().Add(-time.Minute)
	expired.UpdatedAt = time.Now().Add(-2*time.Minute)
	snapshot.Leases["g"]["a"] = expired
	for i := range snapshot.Owners {
		snapshot.Owners[i].LeaseGeneration = ^uint64(0)
	}
	snapshot.Revision++
	if err := store.CompareAndSwap(ctx, snapshot.Revision-1, snapshot); err != nil { t.Fatal(err) }

	leases["a"] = ResourceRecoveryTaskEventConsumerLease{
		GroupID: "g", ConsumerID: "a", Generation: 1,
		ExpiresAt: time.Now().Add(time.Hour), UpdatedAt: time.Now(),
	}
	owners[0].LeaseGeneration = 1
	handoff, err := NewResourceRecoveryTaskConsumerCoordinationHandoffStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := handoff.CommitRecoveryHandoff(ctx, snapshot.Revision, group, leases, owners); err == nil {
		t.Fatal("recovery accepted wrapped lease generation")
	}
	got, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if got.Revision != snapshot.Revision || got.Leases["g"]["a"].Generation != ^uint64(0) {
		t.Fatal("generation overflow rejection mutated the persisted lease")
	}
}
