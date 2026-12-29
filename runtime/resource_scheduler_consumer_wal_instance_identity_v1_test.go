package runtime

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestFileWALInstanceIdentityV1PersistsAcrossReopenAndDiffersByFile(t *testing.T) {
	dir := t.TempDir()
	pathA := filepath.Join(dir, "a.wal")
	first, err := OpenFileResourceRecoveryTaskConsumerWALV1(pathA)
	if err != nil { t.Fatal(err) }
	idA, err := first.WALIdentity()
	if err != nil { t.Fatal(err) }
	if idA == "" || first.WALLocation() == "" { t.Fatal("WAL returned empty identity or location") }
	if err := first.Close(); err != nil { t.Fatal(err) }

	reopened, err := OpenFileResourceRecoveryTaskConsumerWALV1(pathA)
	if err != nil { t.Fatal(err) }
	defer reopened.Close()
	idAgain, err := reopened.WALIdentity()
	if err != nil { t.Fatal(err) }
	if idAgain != idA { t.Fatalf("identity changed after reopen: %q != %q", idAgain, idA) }

	other, err := OpenFileResourceRecoveryTaskConsumerWALV1(filepath.Join(dir, "b.wal"))
	if err != nil { t.Fatal(err) }
	defer other.Close()
	idB, err := other.WALIdentity()
	if err != nil { t.Fatal(err) }
	if idB == idA { t.Fatal("different WAL files received the same instance identity") }
}

func TestWALStreamIdentityV1RejectsDifferentFileAndAllowsOriginalReopen(t *testing.T) {
	ctx := context.Background()
	store, token := newV2OwnershipFixture(t)
	coordination, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := coordination.ActivateOwnership(ctx, token); err != nil { t.Fatal(err) }

	dir := t.TempDir()
	pathA := filepath.Join(dir, "primary.wal")
	walA, err := OpenFileResourceRecoveryTaskConsumerWALV1(pathA)
	if err != nil { t.Fatal(err) }
	committerA, err := NewResourceRecoveryTaskConsumerWALCommitterForStreamV1(walA, coordination, "orders")
	if err != nil { t.Fatal(err) }
	if _, err := committerA.AppendAndCommit(ctx, token, "effect-1", []byte("one")); err != nil { t.Fatalf("initial stream commit: %v", err) }
	originalBytes, err := os.ReadFile(pathA)
	if err != nil { t.Fatal(err) }
	identityA, _ := walA.WALIdentity()
	if err := walA.Close(); err != nil { t.Fatal(err) }

	walB, err := OpenFileResourceRecoveryTaskConsumerWALV1(filepath.Join(dir, "replacement.wal"))
	if err != nil { t.Fatal(err) }
	committerB, err := NewResourceRecoveryTaskConsumerWALCommitterForStreamV1(walB, coordination, "orders")
	if err != nil { t.Fatal(err) }
	recovery := &ResourceRecoveryTaskConsumerWALRecoveryV1{
		Committer: committerB,
		Resolver: func(ResourceRecoveryTaskConsumerWALFrameV1) (ResourceRecoveryTaskConsumerWALReplayTargetV1, error) {
			return ResourceRecoveryTaskConsumerWALReplayTargetV1{Token: token, EffectID: "effect-1"}, nil
		},
	}
	if report, err := recovery.RecoverBytes(ctx, originalBytes); err == nil || report.AlreadyCommitted != 0 {
		t.Fatalf("recovery accepted a different WAL file identity: report=%+v err=%v", report, err)
	}
	if _, err := committerB.AppendAndCommit(ctx, token, "effect-2", []byte("two")); err == nil {
		t.Fatal("different WAL file was allowed to take over an existing stream")
	}
	if got := walB.LastSequence(); got != 0 { t.Fatalf("rejected WAL file was appended before identity claim: sequence=%d", got) }
	if err := walB.Close(); err != nil { t.Fatal(err) }

	walA2, err := OpenFileResourceRecoveryTaskConsumerWALV1(pathA)
	if err != nil { t.Fatal(err) }
	defer walA2.Close()
	identityA2, err := walA2.WALIdentity()
	if err != nil { t.Fatal(err) }
	if identityA2 != identityA { t.Fatal("reopened original WAL lost its durable identity") }
	committerA2, err := NewResourceRecoveryTaskConsumerWALCommitterForStreamV1(walA2, coordination, "orders")
	if err != nil { t.Fatal(err) }
	if sequence, err := committerA2.AppendAndCommit(ctx, token, "effect-2", []byte("two")); err != nil || sequence != 2 {
		t.Fatalf("original WAL could not continue after reopen: sequence=%d err=%v", sequence, err)
	}
	stream, ok, err := coordination.GetWALStream(ctx, "orders")
	if err != nil || !ok { t.Fatalf("stream registry lookup: ok=%v err=%v", ok, err) }
	if stream.WALInstanceID != identityA || stream.WALPath != pathA {
		t.Fatalf("stream identity binding changed: %+v", stream)
	}
}

func TestWALCommitterStreamBindingV1RejectsMutatedIdentity(t *testing.T) {
	ctx := context.Background()
	store, token := newV2OwnershipFixture(t)
	coordination, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := coordination.ActivateOwnership(ctx, token); err != nil { t.Fatal(err) }
	wal, err := OpenFileResourceRecoveryTaskConsumerWALV1(filepath.Join(t.TempDir(), "identity.wal"))
	if err != nil { t.Fatal(err) }
	defer wal.Close()
	committer, err := NewResourceRecoveryTaskConsumerWALCommitterForStreamV1(wal, coordination, "immutable")
	if err != nil { t.Fatal(err) }
	committer.WALPath = committer.WALPath + ".substituted"
	if _, err := committer.AppendAndCommit(ctx, token, "tampered", []byte("must-not-append")); err == nil {
		t.Fatal("mutated committer identity was accepted")
	}
	if got := wal.LastSequence(); got != 0 { t.Fatalf("WAL append occurred before identity validation: sequence=%d", got) }
}

func TestWALStreamIdentityV1RejectsLostSidecarRecreation(t *testing.T) {
	ctx := context.Background()
	store, token := newV2OwnershipFixture(t)
	coordination, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := coordination.ActivateOwnership(ctx, token); err != nil { t.Fatal(err) }
	path := filepath.Join(t.TempDir(), "durable.wal")
	first, err := OpenFileResourceRecoveryTaskConsumerWALV1(path)
	if err != nil { t.Fatal(err) }
	committer, err := NewResourceRecoveryTaskConsumerWALCommitterForStreamV1(first, coordination, "durable-stream")
	if err != nil { t.Fatal(err) }
	if _, err := committer.AppendAndCommit(ctx, token, "one", []byte("one")); err != nil { t.Fatal(err) }
	originalID := committer.WALInstanceID
	if err := first.Close(); err != nil { t.Fatal(err) }
	if err := os.Remove(path + ".identity"); err != nil { t.Fatal(err) }

	reopened, err := OpenFileResourceRecoveryTaskConsumerWALV1(path)
	if err != nil { t.Fatal(err) }
	defer reopened.Close()
	replacement, err := NewResourceRecoveryTaskConsumerWALCommitterForStreamV1(reopened, coordination, "durable-stream")
	if err != nil { t.Fatal(err) }
	if replacement.WALInstanceID == originalID { t.Fatal("deleted identity sidecar unexpectedly retained its identity") }
	if _, err := replacement.AppendAndCommit(ctx, token, "two", []byte("two")); err == nil {
		t.Fatal("WAL with regenerated identity was allowed to inherit existing stream history")
	}
	if got := reopened.LastSequence(); got != 1 { t.Fatalf("rejected regenerated identity appended a frame: sequence=%d", got) }
	stream, ok, err := coordination.GetWALStream(ctx, "durable-stream")
	if err != nil || !ok { t.Fatalf("stream lookup: ok=%v err=%v", ok, err) }
	if stream.WALInstanceID != originalID { t.Fatal("failed replacement attempt changed persisted stream identity") }
}
