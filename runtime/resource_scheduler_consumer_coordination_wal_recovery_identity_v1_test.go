package runtime

import (
	"context"
	"testing"
)

// A resolver must preserve the original effect identity across restarts. The
// payload alone is not sufficient evidence that a different effect is safe.
func TestWALRecoveryV1RejectsChangedResolvedEffectIdentity(t *testing.T) {
	ctx := context.Background()
	store, token := newV2OwnershipFixture(t)
	coordination, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := coordination.ActivateOwnership(ctx, token); err != nil { t.Fatal(err) }
	committer, err := NewResourceRecoveryTaskConsumerWALCommitterV1(&testWALAppenderV1{}, coordination)
	if err != nil { t.Fatal(err) }

	frame := ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 1, Payload: []byte("immutable-payload")}
	data := encodeWALRecoveryFramesForTest(t, frame)
	recovery := &ResourceRecoveryTaskConsumerWALRecoveryV1{
		Committer: committer,
		Resolver: func(ResourceRecoveryTaskConsumerWALFrameV1) (ResourceRecoveryTaskConsumerWALReplayTargetV1, error) {
			return ResourceRecoveryTaskConsumerWALReplayTargetV1{Token: token, EffectID: "original-effect"}, nil
		},
	}
	if _, err := recovery.RecoverBytes(ctx, data); err != nil { t.Fatalf("initial recovery: %v", err) }

	// Simulate an application resolver whose durable mapping was accidentally
	// changed between process runs. The frame bytes and ownership are unchanged.
	recovery.Resolver = func(ResourceRecoveryTaskConsumerWALFrameV1) (ResourceRecoveryTaskConsumerWALReplayTargetV1, error) {
		return ResourceRecoveryTaskConsumerWALReplayTargetV1{Token: token, EffectID: "replacement-effect"}, nil
	}
	if _, err := recovery.RecoverBytes(ctx, data); err == nil {
		t.Fatal("recovery accepted a changed EffectID for an already committed WAL frame")
	}
	effect, found, err := coordination.GetWALCommit(ctx, token.GroupID, token.TaskID, 1)
	if err != nil || !found { t.Fatalf("original commit missing: found=%v err=%v", found, err) }
	if effect.EffectID != "original-effect" || string(effect.Payload) != "immutable-payload" {
		t.Fatalf("authoritative commit changed: %+v", effect)
	}
}

// Recovery progress may be lost after the coordination transaction succeeds.
// A subsequent pass must discover the authoritative commit and must not apply
// the effect a second time.
func TestWALRecoveryV1RecognizesCommitAfterLostRecoveryProgress(t *testing.T) {
	ctx := context.Background()
	store, token := newV2OwnershipFixture(t)
	coordination, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := coordination.ActivateOwnership(ctx, token); err != nil { t.Fatal(err) }
	committer, err := NewResourceRecoveryTaskConsumerWALCommitterV1(&testWALAppenderV1{}, coordination)
	if err != nil { t.Fatal(err) }
	data := encodeWALRecoveryFramesForTest(t,
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 1, Payload: []byte("one")},
	)
	recovery := &ResourceRecoveryTaskConsumerWALRecoveryV1{
		Committer: committer,
		Resolver: func(ResourceRecoveryTaskConsumerWALFrameV1) (ResourceRecoveryTaskConsumerWALReplayTargetV1, error) {
			return ResourceRecoveryTaskConsumerWALReplayTargetV1{Token: token, EffectID: "effect-one"}, nil
		},
	}
	// Model the crash boundary: the authoritative effect exists, but the caller
	// has no persisted indication that its recovery pass completed.
	if err := coordination.CommitWALFenced(ctx, token, 1, "effect-one", []byte("one")); err != nil { t.Fatal(err) }
	report, err := recovery.RecoverBytes(ctx, data)
	if err != nil { t.Fatal(err) }
	if report.Replayed != 0 || report.AlreadyCommitted != 1 || report.LastSequence != 1 {
		t.Fatalf("unexpected recovery report after lost progress: %+v", report)
	}
}
