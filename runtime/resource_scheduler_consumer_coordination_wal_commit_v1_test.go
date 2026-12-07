package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestWALCommitterV1AppendAndCommit(t *testing.T) {
	ctx := context.Background()
	store, token := newV2OwnershipFixture(t)
	coordination, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := coordination.ActivateOwnership(ctx, token); err != nil { t.Fatal(err) }
	wal, err := OpenFileResourceRecoveryTaskConsumerWALV1(filepath.Join(t.TempDir(), "events.wal"))
	if err != nil { t.Fatal(err) }
	defer wal.Close()
	committer, err := NewResourceRecoveryTaskConsumerWALCommitterV1(wal, coordination)
	if err != nil { t.Fatal(err) }

	sequence, err := committer.AppendAndCommit(ctx, token, "effect-1", []byte("payload-1"))
	if err != nil { t.Fatal(err) }
	if sequence != 1 { t.Fatalf("sequence=%d want 1", sequence) }
	effect, ok, err := coordination.GetEffect(ctx, token.GroupID, token.TaskID, "effect-1")
	if err != nil || !ok { t.Fatalf("committed effect missing: ok=%v err=%v", ok, err) }
	if effect.WALSequence != sequence || string(effect.Payload) != "payload-1" {
		t.Fatalf("effect does not match WAL frame: %+v", effect)
	}
	bySequence, found, err := coordination.GetWALCommit(ctx, token.GroupID, token.TaskID, sequence)
	if err != nil || !found || bySequence.EffectID != "effect-1" {
		t.Fatalf("WAL sequence lookup=%+v found=%v err=%v", bySequence, found, err)
	}
	last, err := coordination.LastCommittedWALSequence(ctx, token.GroupID, token.TaskID)
	if err != nil || last != sequence { t.Fatalf("last committed WAL sequence=%d err=%v", last, err) }
}

func TestWALCommitterV1ReplaysDurableFrameAfterCoordinationFailure(t *testing.T) {
	ctx := context.Background()
	memory, token := newV2OwnershipFixture(t)
	initial, err := memory.Load(ctx)
	if err != nil { t.Fatal(err) }

	dir := t.TempDir()
	coordinationPath := filepath.Join(dir, "coordination.json")
	fileStore, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(coordinationPath)
	if err != nil { t.Fatal(err) }
	if err := fileStore.CompareAndSwap(ctx, 0, initial); err != nil { t.Fatal(err) }
	coordination, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(fileStore)
	if err != nil { t.Fatal(err) }

	walPath := filepath.Join(dir, "events.wal")
	wal, err := OpenFileResourceRecoveryTaskConsumerWALV1(walPath)
	if err != nil { t.Fatal(err) }
	committer, err := NewResourceRecoveryTaskConsumerWALCommitterV1(wal, coordination)
	if err != nil { t.Fatal(err) }

	// Ownership is deliberately inactive. AppendAndCommit must fsync the WAL
	// frame, then fail at the coordination boundary without losing its sequence.
	sequence, err := committer.AppendAndCommit(ctx, token, "recover-me", []byte("durable-before-cas"))
	if err == nil || sequence != 1 {
		t.Fatalf("expected durable frame plus failed coordination commit, sequence=%d err=%v", sequence, err)
	}
	if got := wal.LastSequence(); got != 1 { t.Fatalf("durable WAL last sequence=%d, want 1", got) }
	if err := wal.Close(); err != nil { t.Fatal(err) }

	// Reopen both stores to model a process restart after the WAL fsync and
	// before the coordination commit.
	reopenedStore, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(coordinationPath)
	if err != nil { t.Fatal(err) }
	reopenedCoordination, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(reopenedStore)
	if err != nil { t.Fatal(err) }
	if err := reopenedCoordination.ActivateOwnership(ctx, token); err != nil { t.Fatal(err) }

	reopenedWAL, err := OpenFileResourceRecoveryTaskConsumerWALV1(walPath)
	if err != nil { t.Fatal(err) }
	defer reopenedWAL.Close()
	reopenedCommitter, err := NewResourceRecoveryTaskConsumerWALCommitterV1(reopenedWAL, reopenedCoordination)
	if err != nil { t.Fatal(err) }
	data, err := os.ReadFile(walPath)
	if err != nil { t.Fatal(err) }

	recovery := &ResourceRecoveryTaskConsumerWALRecoveryV1{
		Committer: reopenedCommitter,
		Resolver: func(frame ResourceRecoveryTaskConsumerWALFrameV1) (ResourceRecoveryTaskConsumerWALReplayTargetV1, error) {
			if frame.Sequence != 1 || string(frame.Payload) != "durable-before-cas" {
				return ResourceRecoveryTaskConsumerWALReplayTargetV1{}, errors.New("unexpected recovered WAL frame")
			}
			return ResourceRecoveryTaskConsumerWALReplayTargetV1{Token: token, EffectID: "recover-me"}, nil
		},
	}
	first, err := recovery.RecoverBytes(ctx, data)
	if err != nil { t.Fatalf("replay durable frame after restart: %v", err) }
	if first.Frames != 1 || first.Replayed != 1 || first.AlreadyCommitted != 0 || first.LastSequence != 1 {
		t.Fatalf("unexpected first recovery report: %+v", first)
	}
	second, err := recovery.RecoverBytes(ctx, data)
	if err != nil { t.Fatalf("idempotent recovery after restart: %v", err) }
	if second.Frames != 1 || second.Replayed != 0 || second.AlreadyCommitted != 1 || second.LastSequence != 1 {
		t.Fatalf("unexpected idempotent recovery report: %+v", second)
	}

	effect, ok, err := reopenedCoordination.GetEffect(ctx, token.GroupID, token.TaskID, "recover-me")
	if err != nil || !ok || effect.WALSequence != 1 || string(effect.Payload) != "durable-before-cas" {
		t.Fatalf("replayed effect=%+v ok=%v err=%v", effect, ok, err)
	}
	last, err := reopenedCoordination.LastCommittedWALSequence(ctx, token.GroupID, token.TaskID)
	if err != nil || last != 1 { t.Fatalf("committed sequence after recovery=%d err=%v", last, err) }
}

func TestWALCommitterV1RejectsStaleOwnerDuringReplay(t *testing.T) {
	ctx := context.Background()
	store, old := newV2OwnershipFixture(t)
	coordination, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := coordination.ActivateOwnership(ctx, old); err != nil { t.Fatal(err) }
	if err := coordination.CommitWALFenced(ctx, old, 1, "before-handoff", []byte("accepted")); err != nil { t.Fatal(err) }

	snapshot, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	group := snapshot.Groups["g"]
	group.Revision++
	group.Epoch++
	group.Assignment = ResourceRecoveryTaskConsumerAssignment{GroupID:"g", Epoch:group.Epoch, TasksByConsumer:map[string][]string{"b":{"task"}}}
	group.Rebalance = &ResourceRecoveryTaskConsumerRebalanceSnapshot{
		GroupID:"g", Epoch:group.Epoch, Phase:ResourceRecoveryTaskConsumerRebalanceCommitted,
		PendingRevocations:map[string][]string{}, AcknowledgedRevocations:map[string][]string{},
		GrantsByConsumer:map[string][]string{}, Assignment:cloneResourceRecoveryTaskConsumerAssignment(group.Assignment),
	}
	snapshot.Groups["g"] = group
	next := old
	next.ConsumerID = "b"
	next.AssignmentEpoch = group.Epoch
	next.MemberGeneration = 1
	next.LeaseGeneration = 2
	snapshot.Leases["g"]["b"] = ResourceRecoveryTaskEventConsumerLease{GroupID:"g", ConsumerID:"b", Generation:2, ExpiresAt:group.Members["b"].ExpiresAt, UpdatedAt:group.UpdatedAt}
	snapshot.Owners[0] = next
	snapshot.Revision++
	if err := store.CompareAndSwap(ctx, snapshot.Revision-1, snapshot); err != nil { t.Fatal(err) }

	wal, err := OpenFileResourceRecoveryTaskConsumerWALV1(filepath.Join(t.TempDir(), "events.wal"))
	if err != nil { t.Fatal(err) }
	defer wal.Close()
	committer, err := NewResourceRecoveryTaskConsumerWALCommitterV1(wal, coordination)
	if err != nil { t.Fatal(err) }
	err = committer.ReplayFrame(ctx, old, ResourceRecoveryTaskConsumerWALFrameV1{Sequence:2, Payload:[]byte("late")}, "late")
	if err == nil { t.Fatal("stale owner replay was accepted") }
	if errors.Is(err, context.Canceled) { t.Fatalf("unexpected cancellation: %v", err) }
}

func TestWALCommitterV1PersistsSequenceAcrossCoordinationRestart(t *testing.T) {
	ctx := context.Background()
	memory, token := newV2OwnershipFixture(t)
	initial, err := memory.Load(ctx)
	if err != nil { t.Fatal(err) }
	path := filepath.Join(t.TempDir(), "coordination.json")
	fileStore, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
	if err != nil { t.Fatal(err) }
	if err := fileStore.CompareAndSwap(ctx, 0, initial); err != nil { t.Fatal(err) }
	coordination, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(fileStore)
	if err != nil { t.Fatal(err) }
	if err := coordination.ActivateOwnership(ctx, token); err != nil { t.Fatal(err) }
	if err := coordination.CommitWALFenced(ctx, token, 17, "persisted", []byte("durable")); err != nil { t.Fatal(err) }

	reopened, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
	if err != nil { t.Fatal(err) }
	reopenedOwnership, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(reopened)
	if err != nil { t.Fatal(err) }
	effect, ok, err := reopenedOwnership.GetEffect(ctx, token.GroupID, token.TaskID, "persisted")
	if err != nil || !ok { t.Fatalf("reopened effect missing: ok=%v err=%v", ok, err) }
	if effect.WALSequence != 17 || string(effect.Payload) != "durable" {
		t.Fatalf("reopened WAL effect=%+v", effect)
	}
}


func TestWALCommitterV1PersistsIndependentStreamSequences(t *testing.T) {
	ctx := context.Background()
	store, token := newV2OwnershipFixture(t)
	coordination, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := coordination.ActivateOwnership(ctx, token); err != nil { t.Fatal(err) }

	// Two independent WAL streams may legitimately start at sequence one for
	// the same task. Their coordination identities must remain distinct.
	if err := coordination.CommitWALFencedStream(ctx, token, "stream-alpha", 1, "effect-alpha", []byte("alpha")); err != nil {
		t.Fatalf("commit first stream: %v", err)
	}
	if err := coordination.CommitWALFencedStream(ctx, token, "stream-beta", 1, "effect-beta", []byte("beta")); err != nil {
		t.Fatalf("commit second stream with reused sequence: %v", err)
	}
	for _, tc := range []struct{ stream, effect, payload string }{
		{"stream-alpha", "effect-alpha", "alpha"},
		{"stream-beta", "effect-beta", "beta"},
	} {
		got, ok, err := coordination.GetWALCommitStream(ctx, token.GroupID, token.TaskID, tc.stream, 1)
		if err != nil || !ok { t.Fatalf("lookup %s: ok=%v err=%v", tc.stream, ok, err) }
		if got.WALStreamID != tc.stream || got.EffectID != tc.effect || string(got.Payload) != tc.payload {
			t.Fatalf("wrong stream commit for %s: %+v", tc.stream, got)
		}
	}
	if _, found, err := coordination.GetWALCommit(ctx, token.GroupID, token.TaskID, 1); err != nil || found {
		t.Fatalf("legacy lookup crossed into a named stream: found=%v err=%v", found, err)
	}
	if last, err := coordination.LastCommittedWALSequence(ctx, token.GroupID, token.TaskID); err != nil || last != 0 {
		t.Fatalf("legacy sequence watermark included named streams: last=%d err=%v", last, err)
	}
	for _, stream := range []string{"stream-alpha", "stream-beta"} {
		if last, err := coordination.LastCommittedWALSequenceForStream(ctx, token.GroupID, token.TaskID, stream); err != nil || last != 1 {
			t.Fatalf("stream %q sequence watermark=%d err=%v", stream, last, err)
		}
	}
	snapshot, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if err := ValidateResourceRecoveryTaskConsumerCoordinationSnapshotV2(snapshot); err != nil {
		t.Fatalf("snapshot with independent WAL stream sequences is invalid: %v", err)
	}
}


func TestWALCommitterForStreamPersistsStreamID(t *testing.T) {
	ctx := context.Background()
	store, token := newV2OwnershipFixture(t)
	coordination, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := coordination.ActivateOwnership(ctx, token); err != nil { t.Fatal(err) }
	wal, err := OpenFileResourceRecoveryTaskConsumerWALV1(filepath.Join(t.TempDir(), "stream.wal"))
	if err != nil { t.Fatal(err) }
	defer wal.Close()

	committer, err := NewResourceRecoveryTaskConsumerWALCommitterForStreamV1(wal, coordination, "orders-v1")
	if err != nil { t.Fatal(err) }
	sequence, err := committer.AppendAndCommit(ctx, token, "order-1", []byte("order-payload"))
	if err != nil { t.Fatal(err) }
	if sequence != 1 { t.Fatalf("sequence=%d want 1", sequence) }

	effect, found, err := coordination.GetWALCommitStream(ctx, token.GroupID, token.TaskID, "orders-v1", sequence)
	if err != nil || !found { t.Fatalf("stream commit lookup: found=%v err=%v", found, err) }
	if effect.WALStreamID != "orders-v1" || effect.EffectID != "order-1" {
		t.Fatalf("stream identity was not persisted: %+v", effect)
	}
}
