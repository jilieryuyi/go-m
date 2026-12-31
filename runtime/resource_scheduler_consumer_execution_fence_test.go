package runtime

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

func newFencedExecutionFixture(t *testing.T) (*ResourceRecoveryTaskConsumerFencedExecution, *MemoryResourceRecoveryTaskConsumerFencedEffectStore, ResourceRecoveryTaskConsumerOwnershipToken) {
	t.Helper()
	ctx := context.Background()
	groups := NewMemoryResourceRecoveryTaskConsumerGroupStateStore()
	leases := NewMemoryResourceRecoveryTaskEventConsumerLeaseStore()
	state := ownershipTestState("worker-a", 3, 8)
	if err := groups.CompareAndSwap(ctx, 0, state); err != nil {
		t.Fatal(err)
	}
	lease, err := leases.Acquire(ctx, state.GroupID, "worker-a", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	token, err := NewResourceRecoveryTaskConsumerOwnershipToken(state, lease, "task-1")
	if err != nil {
		t.Fatal(err)
	}
	fences := NewMemoryResourceRecoveryTaskConsumerFencedEffectStore()
	executor, err := NewResourceRecoveryTaskConsumerFencedExecution(groups, leases, fences, fences)
	if err != nil {
		t.Fatal(err)
	}
	return executor, fences, token
}

func TestFencedExecutionCommitsComputedResult(t *testing.T) {
	executor, fences, token := newFencedExecutionFixture(t)
	called := false
	err := executor.Execute(context.Background(), token, "result", func(context.Context) ([]byte, error) {
		called = true
		return []byte("computed"), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("compute callback was not called")
	}
	got, ok := fences.GetEffect(token.GroupID, token.TaskID, "result")
	if !ok || string(got.Payload) != "computed" {
		t.Fatalf("committed result = %+v, exists=%v", got, ok)
	}
}

func TestFencedExecutionRejectsOwnershipLostDuringComputation(t *testing.T) {
	executor, fences, token := newFencedExecutionFixture(t)
	replacement := token
	replacement.AssignmentEpoch++
	replacement.ConsumerID = "worker-b"
	replacement.MemberGeneration++
	replacement.LeaseGeneration++
	called := false
	err := executor.Execute(context.Background(), token, "late-result", func(context.Context) ([]byte, error) {
		called = true
		if err := fences.ActivateOwnership(context.Background(), replacement); err != nil {
			t.Fatalf("simulate ownership takeover: %v", err)
		}
		return []byte("must-not-commit"), nil
	})
	if !called {
		t.Fatal("compute callback was not called")
	}
	if err == nil || !strings.Contains(err.Error(), "stale task ownership token") {
		t.Fatalf("execution error = %v, want stale ownership rejection", err)
	}
	if _, ok := fences.GetEffect(token.GroupID, token.TaskID, "late-result"); ok {
		t.Fatal("result from superseded owner was committed")
	}
}

func TestFencedExecutionRejectsInvalidRequestBeforeCompute(t *testing.T) {
	executor, _, token := newFencedExecutionFixture(t)
	called := false
	if err := executor.Execute(context.Background(), token, "", func(context.Context) ([]byte, error) {
		called = true
		return nil, nil
	}); err == nil {
		t.Fatal("empty effect ID accepted")
	}
	if called {
		t.Fatal("compute callback ran for invalid request")
	}
}

type fencedExecutionGroupSnapshotStore struct {
	state ResourceRecoveryTaskConsumerGroupState
}

func (s fencedExecutionGroupSnapshotStore) Load(ctx context.Context, groupID string) (ResourceRecoveryTaskConsumerGroupState, bool, error) {
	if err := ctx.Err(); err != nil {
		return ResourceRecoveryTaskConsumerGroupState{}, false, err
	}
	if groupID != s.state.GroupID {
		return ResourceRecoveryTaskConsumerGroupState{}, false, nil
	}
	return cloneResourceRecoveryTaskConsumerGroupState(s.state), true, nil
}

func (s fencedExecutionGroupSnapshotStore) CompareAndSwap(ctx context.Context, expectedRevision uint64, next ResourceRecoveryTaskConsumerGroupState) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if expectedRevision != s.state.Revision {
		return fmt.Errorf("consumer group revision conflict: expected %d, actual %d", expectedRevision, s.state.Revision)
	}
	s.state = cloneResourceRecoveryTaskConsumerGroupState(next)
	return nil
}

type expireV2LeaseAtCommitBoundary struct {
	snapshotStore ResourceRecoveryTaskConsumerCoordinationStoreV2
	adapter *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2
	token ResourceRecoveryTaskConsumerOwnershipToken
}

func (s expireV2LeaseAtCommitBoundary) CommitFenced(ctx context.Context, token ResourceRecoveryTaskConsumerOwnershipToken, effectID string, payload []byte) error {
	snapshot, err := s.snapshotStore.Load(ctx)
	if err != nil {
		return err
	}
	lease := snapshot.Leases[token.GroupID][token.ConsumerID]
	lease.ExpiresAt = time.Now().Add(-time.Second)
	lease.UpdatedAt = time.Now()
	snapshot.Leases[token.GroupID][token.ConsumerID] = lease
	nextRevision := snapshot.Revision + 1
	snapshot.Revision = nextRevision
	if err := s.snapshotStore.CompareAndSwap(ctx, nextRevision-1, snapshot); err != nil {
		return err
	}
	return s.adapter.CommitFenced(ctx, token, effectID, payload)
}

func TestFencedExecutionRejectsLeaseExpiredAtAtomicCommitBoundary(t *testing.T) {
	ctx := context.Background()
	v2Store, token := newV2OwnershipFixture(t)
	ownership, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(v2Store)
	if err != nil {
		t.Fatal(err)
	}
	leaseValidator, err := NewResourceRecoveryTaskConsumerCoordinationLeaseStoreV2(v2Store)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := v2Store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	groups := fencedExecutionGroupSnapshotStore{state: snapshot.Groups[token.GroupID]}
	commitBoundary := expireV2LeaseAtCommitBoundary{
		snapshotStore: v2Store,
		adapter: ownership,
		token: token,
	}
	executor, err := NewResourceRecoveryTaskConsumerFencedExecution(groups, leaseValidator, ownership, commitBoundary)
	if err != nil {
		t.Fatal(err)
	}

	err = executor.Execute(ctx, token, "lease-expired-result", func(context.Context) ([]byte, error) {
		return []byte("must-not-commit"), nil
	})
	if err == nil || !strings.Contains(err.Error(), "lease") {
		t.Fatalf("execution error = %v, want lease-loss rejection", err)
	}
	got, exists, err := ownership.GetEffect(ctx, token.GroupID, token.TaskID, "lease-expired-result")
	if err != nil {
		t.Fatal(err)
	}
	if exists {
		t.Fatalf("expired lease committed effect: %+v", got)
	}
}


func TestFencedExecutionCommitsResultAndOutboxAtomically(t *testing.T) {
	ctx := context.Background()
	store, token := newV2OwnershipFixture(t)
	ownership, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil { t.Fatal(err) }
	leases, err := NewResourceRecoveryTaskConsumerCoordinationLeaseStoreV2(store)
	if err != nil { t.Fatal(err) }
	snapshot, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	groups := fencedExecutionGroupSnapshotStore{state:snapshot.Groups[token.GroupID]}
	executor, err := NewResourceRecoveryTaskConsumerFencedExecution(groups, leases, ownership, ownership)
	if err != nil { t.Fatal(err) }
	err = executor.ExecuteWithOutbox(ctx, token, "effect-outbox", "delivery-1", func(context.Context) ([]byte, error) {
		return []byte("deliver me"), nil
	})
	if err != nil { t.Fatal(err) }
	updated, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if len(updated.Effects) != 1 || len(updated.Outbox) != 1 {
		t.Fatalf("effects/outbox = %d/%d, want 1/1", len(updated.Effects), len(updated.Outbox))
	}
	if updated.Effects[0].EffectID != "effect-outbox" || updated.Outbox[0].ID != "delivery-1" {
		t.Fatalf("effect/outbox pair mismatch: %+v / %+v", updated.Effects[0], updated.Outbox[0])
	}
}
