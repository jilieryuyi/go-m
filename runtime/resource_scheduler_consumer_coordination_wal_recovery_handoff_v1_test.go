package runtime

import (
	"context"
	"testing"
)

func TestWALRecoveryV1RejectsOwnershipEpochRebindingAfterHandoff(t *testing.T) {
	ctx := context.Background()
	store, nextGroup, leases, nextOwners := newV2HandoffFixture(t)
	oldToken := ResourceRecoveryTaskConsumerOwnershipToken{
		GroupID: "g", ConsumerID: "a", TaskID: "t1",
		AssignmentEpoch: 1, MemberGeneration: 1, LeaseGeneration: 1,
	}
	coordination, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := coordination.ActivateOwnership(ctx, oldToken); err != nil { t.Fatal(err) }
	if err := coordination.CommitWALFenced(ctx, oldToken, 1, "effect-before-handoff", []byte("payload")); err != nil {
		t.Fatal(err)
	}

	// Publish a real epoch-2 assignment that keeps t1 on consumer a.
	handoff, err := NewResourceRecoveryTaskConsumerCoordinationHandoffStoreV2(store)
	if err != nil { t.Fatal(err) }
	snapshot, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if err := handoff.CommitHandoff(ctx, snapshot.Revision, nextGroup, leases, nextOwners); err != nil {
		t.Fatalf("commit assignment handoff: %v", err)
	}
	newToken := nextOwners[0]
	if newToken.TaskID != oldToken.TaskID || newToken.AssignmentEpoch == oldToken.AssignmentEpoch {
		t.Fatalf("fixture did not advance the task ownership epoch: old=%+v new=%+v", oldToken, newToken)
	}

	committer, err := NewResourceRecoveryTaskConsumerWALCommitterV1(&testWALAppenderV1{}, coordination)
	if err != nil { t.Fatal(err) }
	data := encodeWALRecoveryFramesForTest(t,
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 1, Payload: []byte("payload")},
	)
	recovery := &ResourceRecoveryTaskConsumerWALRecoveryV1{
		Committer: committer,
		Resolver: func(ResourceRecoveryTaskConsumerWALFrameV1) (ResourceRecoveryTaskConsumerWALReplayTargetV1, error) {
			// Incorrectly resolving an old frame to the current epoch must fail.
			return ResourceRecoveryTaskConsumerWALReplayTargetV1{Token: newToken, EffectID: "effect-before-handoff"}, nil
		},
	}
	if _, err := recovery.RecoverBytes(ctx, data); err == nil {
		t.Fatal("recovery rebound a committed epoch-1 frame to the epoch-2 owner")
	}

	// The original token remains valid evidence of who committed this already
	// durable effect. Recognizing that exact commit is read-only and idempotent.
	recovery.Resolver = func(ResourceRecoveryTaskConsumerWALFrameV1) (ResourceRecoveryTaskConsumerWALReplayTargetV1, error) {
		return ResourceRecoveryTaskConsumerWALReplayTargetV1{Token: oldToken, EffectID: "effect-before-handoff"}, nil
	}
	report, err := recovery.RecoverBytes(ctx, data)
	if err != nil { t.Fatalf("recognize original committed owner after handoff: %v", err) }
	if report.Replayed != 0 || report.AlreadyCommitted != 1 {
		t.Fatalf("unexpected post-handoff recovery report: %+v", report)
	}
}

func TestWALRecoveryV1RejectsUncommittedFrameFromPreviousEpoch(t *testing.T) {
	ctx := context.Background()
	store, nextGroup, leases, nextOwners := newV2HandoffFixture(t)
	oldToken := ResourceRecoveryTaskConsumerOwnershipToken{
		GroupID: "g", ConsumerID: "a", TaskID: "t1",
		AssignmentEpoch: 1, MemberGeneration: 1, LeaseGeneration: 1,
	}
	coordination, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := coordination.ActivateOwnership(ctx, oldToken); err != nil { t.Fatal(err) }
	handoff, err := NewResourceRecoveryTaskConsumerCoordinationHandoffStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := handoff.CommitHandoff(ctx, 1, nextGroup, leases, nextOwners); err != nil { t.Fatal(err) }

	committer, err := NewResourceRecoveryTaskConsumerWALCommitterV1(&testWALAppenderV1{}, coordination)
	if err != nil { t.Fatal(err) }
	recovery := &ResourceRecoveryTaskConsumerWALRecoveryV1{
		Committer: committer,
		Resolver: func(ResourceRecoveryTaskConsumerWALFrameV1) (ResourceRecoveryTaskConsumerWALReplayTargetV1, error) {
			return ResourceRecoveryTaskConsumerWALReplayTargetV1{Token: oldToken, EffectID: "uncommitted-old-epoch"}, nil
		},
	}
	data := encodeWALRecoveryFramesForTest(t,
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 1, Payload: []byte("not-yet-committed")},
	)
	if _, err := recovery.RecoverBytes(ctx, data); err == nil {
		t.Fatal("recovery committed an uncommitted frame with a stale pre-handoff token")
	}
	if _, found, err := coordination.GetWALCommit(ctx, oldToken.GroupID, oldToken.TaskID, 1); err != nil || found {
		t.Fatalf("stale frame unexpectedly committed: found=%v err=%v", found, err)
	}
}
