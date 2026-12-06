package runtime

import (
	"context"
	"errors"
	"testing"
)

func encodeWALRecoveryFramesForTest(t *testing.T, frames ...ResourceRecoveryTaskConsumerWALFrameV1) []byte {
	t.Helper()
	var data []byte
	for _, frame := range frames {
		encoded, err := MarshalResourceRecoveryTaskConsumerWALFrameV1(frame)
		if err != nil { t.Fatal(err) }
		data = append(data, encoded...)
	}
	return data
}

func TestWALRecoveryV1ReplaysMissingFramesAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	store, token := newV2OwnershipFixture(t)
	coordination, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := coordination.ActivateOwnership(ctx, token); err != nil { t.Fatal(err) }
	committer, err := NewResourceRecoveryTaskConsumerWALCommitterV1(
		&testWALAppenderV1{}, coordination,
	)
	if err != nil { t.Fatal(err) }

	recovery := &ResourceRecoveryTaskConsumerWALRecoveryV1{
		Committer: committer,
		Resolver: func(frame ResourceRecoveryTaskConsumerWALFrameV1) (ResourceRecoveryTaskConsumerWALReplayTargetV1, error) {
			return ResourceRecoveryTaskConsumerWALReplayTargetV1{Token:token, EffectID:"effect-" + string(rune('0'+frame.Sequence))}, nil
		},
	}
	data := encodeWALRecoveryFramesForTest(t,
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence:1, Payload:[]byte("one")},
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence:2, Payload:[]byte("two")},
	)
	report, err := recovery.RecoverBytes(ctx, data)
	if err != nil { t.Fatal(err) }
	if report.Frames != 2 || report.Replayed != 2 || report.AlreadyCommitted != 0 || report.LastSequence != 2 {
		t.Fatalf("unexpected first recovery report: %+v", report)
	}
	report, err = recovery.RecoverBytes(ctx, data)
	if err != nil { t.Fatal(err) }
	if report.Frames != 2 || report.Replayed != 0 || report.AlreadyCommitted != 2 || report.LastSequence != 2 {
		t.Fatalf("unexpected idempotent recovery report: %+v", report)
	}
	for sequence, id := range map[uint64]string{1:"effect-1", 2:"effect-2"} {
		effect, ok, err := coordination.GetWALCommit(ctx, token.GroupID, token.TaskID, sequence)
		if err != nil || !ok || effect.EffectID != id { t.Fatalf("sequence %d effect=%+v ok=%v err=%v", sequence, effect, ok, err) }
	}
}

func TestWALRecoveryV1RejectsCorruptTailBeforeAnyCommit(t *testing.T) {
	ctx := context.Background()
	store, token := newV2OwnershipFixture(t)
	coordination, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := coordination.ActivateOwnership(ctx, token); err != nil { t.Fatal(err) }
	committer, err := NewResourceRecoveryTaskConsumerWALCommitterV1(&testWALAppenderV1{}, coordination)
	if err != nil { t.Fatal(err) }
	recovery := &ResourceRecoveryTaskConsumerWALRecoveryV1{
		Committer: committer,
		Resolver: func(ResourceRecoveryTaskConsumerWALFrameV1) (ResourceRecoveryTaskConsumerWALReplayTargetV1, error) {
			return ResourceRecoveryTaskConsumerWALReplayTargetV1{Token:token, EffectID:"effect"}, nil
		},
	}
	data := encodeWALRecoveryFramesForTest(t, ResourceRecoveryTaskConsumerWALFrameV1{Sequence:1, Payload:[]byte("good")})
	data = append(data, 0x47, 0x4d, 0x57)
	if _, err := recovery.RecoverBytes(ctx, data); !errors.Is(err, ErrResourceRecoveryTaskConsumerWALTruncatedFrame) {
		t.Fatalf("corrupt tail error=%v", err)
	}
	if _, found, err := coordination.GetWALCommit(ctx, token.GroupID, token.TaskID, 1); err != nil || found {
		t.Fatalf("valid prefix was committed despite invalid tail: found=%v err=%v", found, err)
	}
}

func TestWALRecoveryV1RejectsCommittedSequencePayloadConflict(t *testing.T) {
	ctx := context.Background()
	store, token := newV2OwnershipFixture(t)
	coordination, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := coordination.ActivateOwnership(ctx, token); err != nil { t.Fatal(err) }
	if err := coordination.CommitWALFenced(ctx, token, 1, "original", []byte("original-payload")); err != nil { t.Fatal(err) }
	committer, err := NewResourceRecoveryTaskConsumerWALCommitterV1(&testWALAppenderV1{}, coordination)
	if err != nil { t.Fatal(err) }
	recovery := &ResourceRecoveryTaskConsumerWALRecoveryV1{
		Committer: committer,
		Resolver: func(ResourceRecoveryTaskConsumerWALFrameV1) (ResourceRecoveryTaskConsumerWALReplayTargetV1, error) {
			return ResourceRecoveryTaskConsumerWALReplayTargetV1{Token:token, EffectID:"different"}, nil
		},
	}
	data := encodeWALRecoveryFramesForTest(t, ResourceRecoveryTaskConsumerWALFrameV1{Sequence:1, Payload:[]byte("different-payload")})
	if _, err := recovery.RecoverBytes(ctx, data); err == nil { t.Fatal("conflicting committed WAL sequence was accepted") }
}

type testWALAppenderV1 struct { sequence uint64 }
func (a *testWALAppenderV1) Append([]byte) (uint64, error) { a.sequence++; return a.sequence, nil }
