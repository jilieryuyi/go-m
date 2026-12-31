package runtime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWALManifestV1FileStoreCASAndRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "wal.manifest.json")
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(path)
	if err != nil { t.Fatal(err) }
	initial, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if initial.Generation != 0 || initial.Version != resourceRecoveryTaskConsumerWALManifestVersionV1 {
		t.Fatalf("unexpected initial manifest: %+v", initial)
	}

	segmentPath := filepath.Join(filepath.Dir(path), "segment-0001.wal")
	frame, err := MarshalResourceRecoveryTaskConsumerWALFrameV1(ResourceRecoveryTaskConsumerWALFrameV1{Sequence:1, Payload:[]byte("durable frame")})
	if err != nil { t.Fatal(err) }
	if err := os.WriteFile(segmentPath, frame, 0600); err != nil { t.Fatal(err) }
	digest, size, err := ResourceRecoveryTaskConsumerWALSegmentDigestV1(segmentPath)
	if err != nil { t.Fatal(err) }
	next := initial
	next.Generation = 1
	next.Segments = []ResourceRecoveryTaskConsumerWALSegmentV1{{
		ID:"segment-0001", FileName:filepath.Base(segmentPath), FirstSequence:1, LastSequence:1,
		FrameCount:1, ByteSize:size, SHA256:digest, SealedAt:time.Now().UTC(),
	}}
	next.ActiveSegmentID = "segment-0002"
	next.ActiveFileName = "segment-0002.active"
	next.ActiveFirstSequence = 2
	if err := CreateActiveResourceRecoveryTaskConsumerWALSegmentV1(filepath.Dir(path), next.ActiveSegmentID, next.ActiveFileName); err != nil { t.Fatal(err) }
	if err := store.CompareAndSwap(ctx, 0, next); err != nil { t.Fatal(err) }
	if err := VerifyResourceRecoveryTaskConsumerWALSegmentV1(filepath.Dir(path), next.Segments[0]); err != nil { t.Fatal(err) }

	reopened, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(path)
	if err != nil { t.Fatal(err) }
	got, err := reopened.Load(ctx)
	if err != nil { t.Fatal(err) }
	if got.Generation != 1 || got.ActiveSegmentID != "segment-0002" || !EqualWALManifestBytes(got, next) {
		t.Fatalf("manifest did not survive restart: got=%+v want=%+v", got, next)
	}
	if err := reopened.CompareAndSwap(ctx, 0, next); !errors.Is(err, ErrResourceRecoveryTaskConsumerWALManifestConflict) {
		t.Fatalf("stale generation CAS error=%v", err)
	}
}

func TestWALManifestV1RejectsUnsafeAndOverlappingSegments(t *testing.T) {
	base := ResourceRecoveryTaskConsumerWALManifestV1{
		Version:resourceRecoveryTaskConsumerWALManifestVersionV1,
		Segments:[]ResourceRecoveryTaskConsumerWALSegmentV1{{
			ID:"segment-a", FileName:"../escape.wal", FirstSequence:1, LastSequence:3,
			FrameCount:3, ByteSize:128, SHA256:[32]byte{1}, SealedAt:time.Now(),
		}},
	}
	if err := ValidateResourceRecoveryTaskConsumerWALManifestV1(base); err == nil {
		t.Fatal("path traversal segment filename was accepted")
	}
	base.Segments[0].FileName = "segment-a.wal"
	base.Segments = append(base.Segments, ResourceRecoveryTaskConsumerWALSegmentV1{
		ID:"segment-b", FileName:"segment-b.wal", FirstSequence:3, LastSequence:4,
		FrameCount:2, ByteSize:64, SHA256:[32]byte{2}, SealedAt:time.Now(),
	})
	if err := ValidateResourceRecoveryTaskConsumerWALManifestV1(base); err == nil {
		t.Fatal("overlapping segment sequence ranges were accepted")
	}
}


func TestWALManifestV1RejectsNULInSegmentIdentities(t *testing.T) {

	for _, fixture := range []struct {
		name string
		mutate func(*ResourceRecoveryTaskConsumerWALManifestV1)
	}{
		{name: "sealed segment ID", mutate: func(m *ResourceRecoveryTaskConsumerWALManifestV1) { m.Segments[0].ID = "segment\x00hidden" }},
		{name: "sealed segment filename", mutate: func(m *ResourceRecoveryTaskConsumerWALManifestV1) { m.Segments[0].FileName = "segment\x00.wal" }},
		{name: "active segment ID", mutate: func(m *ResourceRecoveryTaskConsumerWALManifestV1) { m.ActiveSegmentID = "active\x00hidden"; m.ActiveFileName = "active.wal"; m.ActiveFirstSequence = 2 }},
		{name: "active segment filename", mutate: func(m *ResourceRecoveryTaskConsumerWALManifestV1) { m.ActiveSegmentID = "active"; m.ActiveFileName = "active\x00.wal"; m.ActiveFirstSequence = 2 }},
	} {
		t.Run("NUL in "+fixture.name, func(t *testing.T) {
			manifest := ResourceRecoveryTaskConsumerWALManifestV1{
				Version: resourceRecoveryTaskConsumerWALManifestVersionV1,
				Segments: []ResourceRecoveryTaskConsumerWALSegmentV1{{
					ID: "segment-a", FileName: "segment-a.wal", FirstSequence: 1, LastSequence: 1,
					FrameCount: 1, ByteSize: 1, SHA256: [32]byte{1}, SealedAt: time.Now(),
				}},
			}
			fixture.mutate(&manifest)
			if err := ValidateResourceRecoveryTaskConsumerWALManifestV1(manifest); err == nil {
				t.Fatal("manifest containing NUL was accepted")
			}
		})
	}
}

func TestWALManifestV1SegmentVerificationRejectsTampering(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "segment.wal")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil { t.Fatal(err) }
	digest, size, err := ResourceRecoveryTaskConsumerWALSegmentDigestV1(path)
	if err != nil { t.Fatal(err) }
	segment := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID:"segment", FileName:filepath.Base(path), FirstSequence:1, LastSequence:1,
		FrameCount:1, ByteSize:size, SHA256:digest, SealedAt:time.Now(),
	}
	if err := VerifyResourceRecoveryTaskConsumerWALSegmentV1(dir, segment); err != nil { t.Fatal(err) }
	if err := os.WriteFile(path, []byte("tampered"), 0600); err != nil { t.Fatal(err) }
	if err := VerifyResourceRecoveryTaskConsumerWALSegmentV1(dir, segment); err == nil {
		t.Fatal("tampered segment passed digest verification")
	}
}


func TestWALManifestV1SegmentReadRejectsEmptyDirectory(t *testing.T) {
	segment := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "segment", FileName: "segment.wal", FirstSequence: 1, LastSequence: 1,
		FrameCount: 1, ByteSize: 1, SHA256: [32]byte{1}, SealedAt: time.Now().UTC(),
	}
	if _, err := ReadVerifiedResourceRecoveryTaskConsumerWALSegmentV1("", segment); err == nil {
		t.Fatal("empty WAL segment directory was accepted")
	}
}

func TestWALManifestV1SegmentReadIsBoundedByDeclaredSize(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "segment.wal")
	data := []byte("expected-prefix-with-unexpected-growth")
	if err := os.WriteFile(path, data, 0600); err != nil { t.Fatal(err) }
	prefix := data[:len("expected")]
	segment := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "segment", FileName: filepath.Base(path), FirstSequence: 1, LastSequence: 1,
		FrameCount: 1, ByteSize: uint64(len(prefix)), SHA256: sha256.Sum256(prefix), SealedAt: time.Now().UTC(),
	}
	if _, err := ReadVerifiedResourceRecoveryTaskConsumerWALSegmentV1(dir, segment); err == nil {
		t.Fatal("segment larger than its declared size was accepted")
	}

	segment.ByteSize = ^uint64(0)
	if err := ValidateResourceRecoveryTaskConsumerWALManifestV1(ResourceRecoveryTaskConsumerWALManifestV1{
		Version: resourceRecoveryTaskConsumerWALManifestVersionV1,
		Segments: []ResourceRecoveryTaskConsumerWALSegmentV1{segment},
	}); err == nil {
		t.Fatal("segment size that cannot be safely bounded was accepted")
	}
}

func TestWALManifestV1RejectsSymlinkSegment(t *testing.T) {
	if os.PathSeparator == '\\' { t.Skip("symlink behavior is platform-dependent") }
	dir := t.TempDir()
	target := filepath.Join(dir, "target.wal")
	link := filepath.Join(dir, "link.wal")
	if err := os.WriteFile(target, []byte("segment"), 0600); err != nil { t.Fatal(err) }
	if err := os.Symlink(target, link); err != nil { t.Skipf("symlink unavailable: %v", err) }
	digest, size, err := ResourceRecoveryTaskConsumerWALSegmentDigestV1(target)
	if err != nil { t.Fatal(err) }
	segment := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID:"link", FileName:filepath.Base(link), FirstSequence:1, LastSequence:1,
		FrameCount:1, ByteSize:size, SHA256:digest, SealedAt:time.Now(),
	}
	if err := VerifyResourceRecoveryTaskConsumerWALSegmentV1(dir, segment); err == nil {
		t.Fatal("symlink segment was accepted")
	}
}

type testWALSegmentProofAppenderV1 struct {
	testWALAppenderV1
	location string
}

func (a *testWALSegmentProofAppenderV1) WALIdentity() (string, error) {
	return strings.Repeat("a", 64), nil
}

func (a *testWALSegmentProofAppenderV1) WALLocation() string {
	return a.location
}

func TestWALSegmentRetentionProofBindsManifestAndCoordination(t *testing.T) {
	ctx := context.Background()
	store, token := newV2OwnershipFixture(t)
	coordination, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := coordination.ActivateOwnership(ctx, token); err != nil { t.Fatal(err) }
	appender := &testWALSegmentProofAppenderV1{location: filepath.Join(t.TempDir(), "segment-proof.wal")}
	committer, err := NewResourceRecoveryTaskConsumerWALCommitterForStreamV1(appender, coordination, "segment-stream")
	if err != nil { t.Fatal(err) }
	if err := coordination.ClaimWALStreamIdentity(ctx, token, "segment-stream", strings.Repeat("a", 64), appender.location); err != nil {
		t.Fatal(err)
	}
	recovery := &ResourceRecoveryTaskConsumerWALRecoveryV1{
		Committer:committer,
		Resolver:func(frame ResourceRecoveryTaskConsumerWALFrameV1) (ResourceRecoveryTaskConsumerWALReplayTargetV1, error) {
			return ResourceRecoveryTaskConsumerWALReplayTargetV1{Token:token, EffectID:"segment-proof-" + string(rune('0'+frame.Sequence))}, nil
		},
	}
	data := encodeWALRecoveryFramesForTest(t,
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence:1, Payload:[]byte("one")},
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence:2, Payload:[]byte("two")},
	)
	if _, err := recovery.RecoverAndCheckpoint(ctx, "segment-stream", data); err != nil { t.Fatal(err) }
	dir := t.TempDir()
	segmentPath := filepath.Join(dir, "segment-0001.wal")
	if err := os.WriteFile(segmentPath, data, 0600); err != nil { t.Fatal(err) }
	digest, size, err := ResourceRecoveryTaskConsumerWALSegmentDigestV1(segmentPath)
	if err != nil { t.Fatal(err) }
	manifestPath := filepath.Join(dir, "wal.manifest.json")
	manifestStore, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(manifestPath)
	if err != nil { t.Fatal(err) }
	manifest, err := manifestStore.Load(ctx)
	if err != nil { t.Fatal(err) }
	manifest.Generation++
	manifest.Segments = []ResourceRecoveryTaskConsumerWALSegmentV1{{
		ID:"segment-0001", FileName:filepath.Base(segmentPath), FirstSequence:1, LastSequence:2,
		FrameCount:2, ByteSize:size, SHA256:digest, SealedAt:time.Now().UTC(),
	}}
	if err := manifestStore.CompareAndSwap(ctx, 0, manifest); err != nil { t.Fatal(err) }
	proof, err := recovery.BuildSegmentRetentionProof(ctx, "segment-stream", manifestStore, dir, "segment-0001")
	if err != nil { t.Fatal(err) }
	if proof.SegmentID != "segment-0001" || proof.ManifestGeneration != 1 || proof.FirstSequence != 1 ||
		proof.LastSequence != 2 || proof.FrameCount != 2 || proof.ProofHash == ([32]byte{}) {
		t.Fatalf("invalid segment retention proof: %+v", proof)
	}
	wrongOwner := token
	wrongOwner.ConsumerID = "different-consumer"
	recovery.Resolver = func(frame ResourceRecoveryTaskConsumerWALFrameV1) (ResourceRecoveryTaskConsumerWALReplayTargetV1, error) {
		return ResourceRecoveryTaskConsumerWALReplayTargetV1{Token:wrongOwner, EffectID:"segment-proof-" + string(rune('0'+frame.Sequence))}, nil
	}
	if _, err := recovery.BuildSegmentRetentionProof(ctx, "segment-stream", manifestStore, dir, "segment-0001"); err == nil {
		t.Fatal("segment retention proof accepted a mismatched owner token")
	}
}

func TestWriteSealedWALSegmentV1ValidatesAndPersists(t *testing.T) {
	dir := t.TempDir()
	data := encodeWALRecoveryFramesForTest(t,
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence:4, Payload:[]byte("four")},
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence:5, Payload:[]byte("five")},
	)
	segment, err := WriteSealedResourceRecoveryTaskConsumerWALSegmentV1(dir, "sealed-1", "sealed-1.wal", data)
	if err != nil { t.Fatal(err) }
	if segment.FirstSequence != 4 || segment.LastSequence != 5 || segment.FrameCount != 2 || segment.ByteSize != uint64(len(data)) {
		t.Fatalf("unexpected sealed metadata: %+v", segment)
	}
	if err := VerifyResourceRecoveryTaskConsumerWALSegmentV1(dir, segment); err != nil { t.Fatal(err) }
	if _, err := WriteSealedResourceRecoveryTaskConsumerWALSegmentV1(dir, "sealed-1", "sealed-1.wal", data); err == nil {
		t.Fatal("O_EXCL segment creation unexpectedly replaced existing segment")
	}
}

func TestWriteSealedWALSegmentV1RejectsCorruptAndEmptyData(t *testing.T) {
	dir := t.TempDir()
	for _, data := range [][]byte{nil, []byte("torn")} {
		if _, err := WriteSealedResourceRecoveryTaskConsumerWALSegmentV1(dir, "invalid", "invalid.wal", data); err == nil {
			t.Fatalf("invalid segment data %q was accepted", data)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "invalid.wal")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalid segment left a file behind: %v", err)
	}
}

func TestCreateActiveWALSegmentV1UsesExclusiveDurableCreation(t *testing.T) {
	dir := t.TempDir()
	if err := CreateActiveResourceRecoveryTaskConsumerWALSegmentV1(dir, "active-1", "active-1.wal"); err != nil { t.Fatal(err) }
	info, err := os.Stat(filepath.Join(dir, "active-1.wal"))
	if err != nil { t.Fatal(err) }
	if info.Size() != 0 || !info.Mode().IsRegular() { t.Fatalf("unexpected active segment: %+v", info) }
	if err := CreateActiveResourceRecoveryTaskConsumerWALSegmentV1(dir, "active-1", "active-1.wal"); err == nil {
		t.Fatal("active segment creation replaced an existing file")
	}
}

func TestWALManifestV1CASCoordinatesIndependentInstances(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "shared.manifest.json")
	first, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(path)
	if err != nil { t.Fatal(err) }
	second, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(path)
	if err != nil { t.Fatal(err) }
	a, err := first.Load(ctx)
	if err != nil { t.Fatal(err) }
	b, err := second.Load(ctx)
	if err != nil { t.Fatal(err) }
	a.Generation++
	if err := first.CompareAndSwap(ctx, 0, a); err != nil { t.Fatal(err) }
	b.Generation++
	if err := second.CompareAndSwap(ctx, 0, b); !errors.Is(err, ErrResourceRecoveryTaskConsumerWALManifestConflict) {
		t.Fatalf("independent stale writer was not fenced: %v", err)
	}
}


func TestWALManifestV1CASRejectsSealedHistoryRemovalAndMutation(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "append-only.manifest.json")
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(path)
	if err != nil { t.Fatal(err) }
	initial, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }

	segmentPath := filepath.Join(filepath.Dir(path), "sealed-1.wal")
	data, err := MarshalResourceRecoveryTaskConsumerWALFrameV1(ResourceRecoveryTaskConsumerWALFrameV1{
		Sequence: 1, Payload: []byte("immutable"),
	})
	if err != nil { t.Fatal(err) }
	segment, err := WriteSealedResourceRecoveryTaskConsumerWALSegmentV1(filepath.Dir(path), "sealed-1", filepath.Base(segmentPath), data)
	if err != nil { t.Fatal(err) }
	initial.Generation = 1
	initial.Segments = []ResourceRecoveryTaskConsumerWALSegmentV1{segment}
	initial.ActiveSegmentID = "active-2"
	initial.ActiveFileName = "active-2.wal"
	initial.ActiveFirstSequence = 2
	if err := CreateActiveResourceRecoveryTaskConsumerWALSegmentV1(filepath.Dir(path), initial.ActiveSegmentID, initial.ActiveFileName); err != nil { t.Fatal(err) }
	if err := store.CompareAndSwap(ctx, 0, initial); err != nil { t.Fatal(err) }

	removed := initial
	removed.Generation = 2
	removed.Segments = []ResourceRecoveryTaskConsumerWALSegmentV1{}
	if err := store.CompareAndSwap(ctx, 1, removed); err == nil {
		t.Fatal("ordinary manifest CAS removed sealed history")
	}

	mutated := initial
	mutated.Generation = 2
	mutated.Segments = append([]ResourceRecoveryTaskConsumerWALSegmentV1(nil), initial.Segments...)
	mutated.Segments[0].SHA256[0] ^= 0xff
	if err := store.CompareAndSwap(ctx, 1, mutated); err == nil {
		t.Fatal("ordinary manifest CAS modified immutable sealed metadata")
	}

	appended := initial
	appended.Generation = 2
	appended.Segments = append(append([]ResourceRecoveryTaskConsumerWALSegmentV1(nil), initial.Segments...), ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "active-2", FileName: "active-2.wal", FirstSequence: 2, LastSequence: 2,
		FrameCount: 1, ByteSize: 1, SHA256: [32]byte{1}, SealedAt: time.Now().UTC(),
	})
	appended.ActiveSegmentID = "active-3"
	appended.ActiveFileName = "active-3.wal"
	appended.ActiveFirstSequence = 3
	if err := store.CompareAndSwap(ctx, 1, appended); err != nil {
		t.Fatalf("append-only manifest extension was rejected: %v", err)
	}
}


func TestWALManifestV1RotationMustSealPreviousActiveIdentity(t *testing.T) {
	sealed := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "active-1", FileName: "active-1.wal", FirstSequence: 10, LastSequence: 12,
		FrameCount: 3, ByteSize: 64, SHA256: [32]byte{1}, SealedAt: time.Now().UTC(),
	}
	current := ResourceRecoveryTaskConsumerWALManifestV1{
		Version: resourceRecoveryTaskConsumerWALManifestVersionV1,
		Generation: 4, Segments: []ResourceRecoveryTaskConsumerWALSegmentV1{},
		ActiveSegmentID: "active-1", ActiveFileName: "active-1.wal", ActiveFirstSequence: 10,
	}
	next := current
	next.Generation++
	next.Segments = []ResourceRecoveryTaskConsumerWALSegmentV1{sealed}
	next.ActiveSegmentID = "active-2"
	next.ActiveFileName = "active-2.wal"
	next.ActiveFirstSequence = 13
	if err := ValidateResourceRecoveryTaskConsumerWALManifestTransitionV1(current, next); err != nil {
		t.Fatalf("valid active-to-sealed rotation rejected: %v", err)
	}

	wrongIdentity := next
	wrongIdentity.Segments = append([]ResourceRecoveryTaskConsumerWALSegmentV1(nil), next.Segments...)
	wrongIdentity.Segments[0].ID = "forged-segment"
	if err := ValidateResourceRecoveryTaskConsumerWALManifestTransitionV1(current, wrongIdentity); err == nil {
		t.Fatal("rotation accepted a sealed segment with a different identity")
	}

	wrongNextSequence := next
	wrongNextSequence.ActiveFirstSequence = 14
	if err := ValidateResourceRecoveryTaskConsumerWALManifestTransitionV1(current, wrongNextSequence); err == nil {
		t.Fatal("rotation accepted a gap after the sealed segment")
	}

	missingSeal := next
	missingSeal.Segments = []ResourceRecoveryTaskConsumerWALSegmentV1{}
	if err := ValidateResourceRecoveryTaskConsumerWALManifestTransitionV1(current, missingSeal); err == nil {
		t.Fatal("rotation changed active segment without sealing the previous one")
	}

	mutatedActive := current
	mutatedActive.Generation++
	mutatedActive.ActiveFirstSequence++
	if err := ValidateResourceRecoveryTaskConsumerWALManifestTransitionV1(current, mutatedActive); err == nil {
		t.Fatal("manifest CAS changed active first sequence without rotation")
	}
}

func TestWALManifestV1RequiresActiveFilename(t *testing.T) {
	manifest := ResourceRecoveryTaskConsumerWALManifestV1{
		Version:resourceRecoveryTaskConsumerWALManifestVersionV1,
		Segments:[]ResourceRecoveryTaskConsumerWALSegmentV1{},
		ActiveSegmentID:"active",
		ActiveFirstSequence:1,
	}
	if err := ValidateResourceRecoveryTaskConsumerWALManifestV1(manifest); err == nil {
		t.Fatal("active segment without filename was accepted")
	}
}


func TestWALManifestV1InjectedPersistenceFailurePreservesCommittedSnapshot(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "wal.manifest.json")
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(path)
	if err != nil { t.Fatal(err) }
	before, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	initial, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	wantErr := errors.New("injected manifest persistence failure")
	calls := 0
	store.persist = func(ResourceRecoveryTaskConsumerWALManifestV1) error {
		calls++
		return wantErr
	}
	next := initial
	next.Generation++
	if err := store.CompareAndSwap(ctx, initial.Generation, next); !errors.Is(err, wantErr) {
		t.Fatalf("persistence failure not propagated: %v", err)
	}
	if calls != 1 { t.Fatalf("persistence seam calls=%d, want 1", calls) }
	after, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	if string(after) != string(before) { t.Fatal("failed manifest persistence changed committed bytes") }
	reopened, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(path)
	if err != nil { t.Fatal(err) }
	persisted, err := reopened.Load(ctx)
	if err != nil { t.Fatal(err) }
	if persisted.Generation != initial.Generation || !EqualWALManifestBytes(persisted, initial) {
		t.Fatalf("failed persistence advanced authoritative generation: got=%+v want=%+v", persisted, initial)
	}
}

func TestWALManifestV1MissingPersistenceOperationFailsClosed(t *testing.T) {
	ctx := context.Background()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(t.TempDir(), "wal.manifest.json"))
	if err != nil { t.Fatal(err) }
	initial, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	store.persist = nil
	next := initial
	next.Generation++
	if err := store.CompareAndSwap(ctx, initial.Generation, next); err == nil {
		t.Fatal("manifest CAS succeeded without a configured persistence operation")
	}
	persisted, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(store.path)
	if err != nil { t.Fatal(err) }
	got, err := persisted.Load(ctx)
	if err != nil { t.Fatal(err) }
	if got.Generation != initial.Generation { t.Fatalf("generation changed without persistence: %d", got.Generation) }
}

func TestWALManifestV1DirectorySyncFailureReportsUncertainCommit(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "wal.manifest.json")
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(path)
	if err != nil { t.Fatal(err) }
	initial, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }

	wantErr := errors.New("injected directory sync failure")
	store.syncDirectory = func(string) error { return wantErr }
	next := initial
	next.Generation++
	if err := store.CompareAndSwap(ctx, initial.Generation, next); !errors.Is(err, ErrResourceRecoveryTaskConsumerWALManifestDurabilityUncertain) {
		t.Fatalf("expected durability-uncertain error, got %v", err)
	} else if !errors.Is(err, wantErr) {
		t.Fatalf("injected cause not preserved: %v", err)
	}

	// Rename has already installed the new manifest. The failed directory Sync
	// means crash durability is uncertain, not that the CAS was rolled back.
	reopened, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(path)
	if err != nil { t.Fatal(err) }
	persisted, err := reopened.Load(ctx)
	if err != nil { t.Fatal(err) }
	if persisted.Generation != next.Generation {
		t.Fatalf("renamed manifest is not visible: got generation %d want %d", persisted.Generation, next.Generation)
	}
}

type failingWALManifestTempFileV1 struct {
	resourceRecoveryTaskConsumerWALManifestTempFileV1
	stage string
	failure error
}
func (f failingWALManifestTempFileV1) Chmod(mode os.FileMode) error {
	if f.stage == "chmod" { return f.failure }; return f.resourceRecoveryTaskConsumerWALManifestTempFileV1.Chmod(mode)
}
func (f failingWALManifestTempFileV1) Write(data []byte) (int, error) {
	if f.stage == "write" { return 0, f.failure }; if f.stage == "short-write" { return len(data)-1, nil }; return f.resourceRecoveryTaskConsumerWALManifestTempFileV1.Write(data)
}
func (f failingWALManifestTempFileV1) Sync() error {
	if f.stage == "sync" { return f.failure }; return f.resourceRecoveryTaskConsumerWALManifestTempFileV1.Sync()
}
func (f failingWALManifestTempFileV1) Close() error {
	if f.stage == "close" { _ = f.resourceRecoveryTaskConsumerWALManifestTempFileV1.Close(); return f.failure }; return f.resourceRecoveryTaskConsumerWALManifestTempFileV1.Close()
}

type walManifestPrimaryAndCloseFaultTempV1 struct {
	resourceRecoveryTaskConsumerWALManifestTempFileV1
	stage string
	primaryErr error
	closeErr error
}

func (f walManifestPrimaryAndCloseFaultTempV1) Chmod(mode os.FileMode) error {
	if f.stage == "chmod" { return f.primaryErr }
	return f.resourceRecoveryTaskConsumerWALManifestTempFileV1.Chmod(mode)
}
func (f walManifestPrimaryAndCloseFaultTempV1) Write(data []byte) (int, error) {
	if f.stage == "write" { return 0, f.primaryErr }
	if f.stage == "short-write" { return len(data)-1, nil }
	return f.resourceRecoveryTaskConsumerWALManifestTempFileV1.Write(data)
}
func (f walManifestPrimaryAndCloseFaultTempV1) Sync() error {
	if f.stage == "sync" { return f.primaryErr }
	return f.resourceRecoveryTaskConsumerWALManifestTempFileV1.Sync()
}
func (f walManifestPrimaryAndCloseFaultTempV1) Close() error {
	_ = f.resourceRecoveryTaskConsumerWALManifestTempFileV1.Close()
	return f.closeErr
}

func TestWALManifestV1LockReleaseRefusesReplacedDirectory(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "wal.manifest.json.lock")
	replacedPath := lockPath + ".original"
	if err := os.Mkdir(lockPath, 0700); err != nil { t.Fatal(err) }
	ownedDir, err := os.Open(lockPath)
	if err != nil { t.Fatal(err) }
	ownedInfo, err := ownedDir.Stat()
	if err != nil { _ = ownedDir.Close(); t.Fatal(err) }

	// Replace only after the owned directory handle is closed. Windows does
	// not permit renaming an open directory; release must still revalidate
	// after Close and refuse to remove a replacement installed at that edge.
	closeAndReplace := func() error {
		if err := ownedDir.Close(); err != nil { return err }
		if err := os.Rename(lockPath, replacedPath); err != nil { return err }
		return os.Mkdir(lockPath, 0700)
	}
	if err := releaseWALManifestLockV1(lockPath, ownedInfo, closeAndReplace, os.Remove); err == nil ||
		!strings.Contains(err.Error(), "ownership changed after close") {
		t.Fatalf("release should refuse a replaced lock directory, got %v", err)
	}
	replacementInfo, statErr := os.Lstat(lockPath)
	if statErr != nil {
		t.Fatalf("replacement lock directory was removed: %v", statErr)
	}
	if replacementInfo.Mode()&os.ModeSymlink != 0 || !replacementInfo.IsDir() {
		t.Fatalf("replacement lock path is not a real directory: mode=%v", replacementInfo.Mode())
	}
	if os.SameFile(ownedInfo, replacementInfo) {
		t.Fatal("replacement lock directory unexpectedly has the original file identity")
	}
}

func TestWALManifestV1LockReleaseErrorsArePropagated(t *testing.T) {
	t.Run("successful load", func(t *testing.T) {
		store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(t.TempDir(), "wal.manifest.json"))
		if err != nil { t.Fatal(err) }
		releaseErr := errors.New("injected manifest lock release failure")
		calls := 0
		store.removeLock = func(string) error { calls++; return releaseErr }
		lockPath := store.path + ".lock"
		t.Cleanup(func() {
			// The injected release failure intentionally leaves the lock
			// directory behind. Remove it before TempDir cleanup, especially
			// on Windows where directory handles and recursive removal interact.
			store.removeLock = os.Remove
			if err := os.Remove(lockPath); err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Errorf("remove injected WAL manifest lock directory: %v", err)
			}
		})
		_, got := store.Load(context.Background())
		if !errors.Is(got, releaseErr) { t.Fatalf("lock release failure not propagated: %v", got) }
		if calls != 1 { t.Fatalf("lock removal called %d times, want 1", calls) }
	})

	t.Run("primary and release failures", func(t *testing.T) {
		store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(t.TempDir(), "wal.manifest.json"))
		if err != nil { t.Fatal(err) }
		primaryErr := ErrResourceRecoveryTaskConsumerWALManifestConflict
		releaseErr := errors.New("injected manifest lock release failure")
		current, loadErr := store.Load(context.Background())
		if loadErr != nil { t.Fatal(loadErr) }
		next := current
		next.Generation = 100
		calls := 0
		store.removeLock = func(string) error { calls++; return releaseErr }
		lockPath := store.path + ".lock"
		t.Cleanup(func() {
			store.removeLock = os.Remove
			if err := os.Remove(lockPath); err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Errorf("remove injected WAL manifest lock directory: %v", err)
			}
		})
		got := store.CompareAndSwap(context.Background(), 99, next)
		if !errors.Is(got, primaryErr) || !errors.Is(got, releaseErr) {
			t.Fatalf("primary and release errors not both preserved: %v", got)
		}
		if calls != 1 { t.Fatalf("lock removal called %d times, want 1", calls) }
	})
}

func TestWALManifestV1AtomicWriterJoinsPrimaryAndTempCloseFailures(t *testing.T) {
	for _, stage := range []string{"chmod", "write", "short-write", "sync"} {
		t.Run(stage, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "wal.manifest.json")
			store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(path)
			if err != nil { t.Fatal(err) }
			initial, err := store.Load(context.Background())
			if err != nil { t.Fatal(err) }
			primaryErr := errors.New("injected " + stage + " failure")
			if stage == "short-write" { primaryErr = io.ErrShortWrite }
			closeErr := errors.New("injected temp close failure")
			closeCalls := 0
			store.createTemp = func(dir, pattern string) (resourceRecoveryTaskConsumerWALManifestTempFileV1, error) {
				file, createErr := os.CreateTemp(dir, pattern)
				if createErr != nil { return nil, createErr }
				return &walManifestPrimaryAndCloseCountedTempV1{
					walManifestPrimaryAndCloseFaultTempV1: walManifestPrimaryAndCloseFaultTempV1{
						resourceRecoveryTaskConsumerWALManifestTempFileV1: file,
						stage: stage, primaryErr: primaryErr, closeErr: closeErr,
					},
					closeCalls: &closeCalls,
				}, nil
			}
			next := initial
			next.Generation++
			got := store.CompareAndSwap(context.Background(), initial.Generation, next)
			if !errors.Is(got, primaryErr) || !errors.Is(got, closeErr) {
				t.Fatalf("primary and close errors not both preserved: %v", got)
			}
			if closeCalls != 1 { t.Fatalf("temp Close called %d times, want 1", closeCalls) }
		})
	}
}

type walManifestPrimaryAndCloseCountedTempV1 struct {
	walManifestPrimaryAndCloseFaultTempV1
	closeCalls *int
}
func (f *walManifestPrimaryAndCloseCountedTempV1) Close() error {
	*f.closeCalls = *f.closeCalls + 1
	return f.walManifestPrimaryAndCloseFaultTempV1.Close()
}

func TestWALManifestV1AtomicWriterPreRenameFaultsPreserveCommittedSnapshot(t *testing.T) {
	for _, stage := range []string{"create", "chmod", "write", "short-write", "sync", "close", "rename"} {
		t.Run(stage, func(t *testing.T) {
			ctx := context.Background()
			path := filepath.Join(t.TempDir(), "wal.manifest.json")
			store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(path)
			if err != nil { t.Fatal(err) }
			before, err := os.ReadFile(path); if err != nil { t.Fatal(err) }
			initial, err := store.Load(ctx); if err != nil { t.Fatal(err) }
			wantErr := errors.New("injected " + stage + " failure")
			store.createTemp = func(dir, pattern string) (resourceRecoveryTaskConsumerWALManifestTempFileV1, error) {
				if stage == "create" { return nil, wantErr }
				file, createErr := os.CreateTemp(dir, pattern); if createErr != nil { return nil, createErr }
				return failingWALManifestTempFileV1{resourceRecoveryTaskConsumerWALManifestTempFileV1:file, stage:stage, failure:wantErr}, nil
			}
			if stage == "rename" {
				store.renameFile = func(oldPath, newPath string) error {
					if filepath.Clean(newPath) == filepath.Clean(path) {
						return wantErr
					}
					// Inject only publication failure; allow independent temp
					// quarantine cleanup to use the real filesystem rename.
					return os.Rename(oldPath, newPath)
				}
			}
			next := initial; next.Generation++
			err = store.CompareAndSwap(ctx, initial.Generation, next)
			if err == nil { t.Fatal("injected pre-rename failure was ignored") }
			if stage == "short-write" { if !errors.Is(err, io.ErrShortWrite) { t.Fatalf("short write not classified: %v", err) } } else if !errors.Is(err, wantErr) { t.Fatalf("injected cause not preserved: %v", err) }
			after, err := os.ReadFile(path); if err != nil { t.Fatal(err) }
			if string(after) != string(before) { t.Fatal("pre-rename failure changed committed manifest") }
		})
	}
}

func TestWALManifestV1CleanupFailurePreservesPrimaryAndCleanupErrors(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "wal.manifest.json")
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(path)
	if err != nil { t.Fatal(err) }
	before, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	initial, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	primaryErr := errors.New("injected file sync failure")
	cleanupErr := errors.New("injected temp cleanup failure")
	store.createTemp = func(dir, pattern string) (resourceRecoveryTaskConsumerWALManifestTempFileV1, error) {
		file, createErr := os.CreateTemp(dir, pattern)
		if createErr != nil { return nil, createErr }
		return failingWALManifestTempFileV1{resourceRecoveryTaskConsumerWALManifestTempFileV1:file, stage:"sync", failure:primaryErr}, nil
	}
	store.removeFile = func(string) error { return cleanupErr }
	next := initial
	next.Generation++
	writeErr := store.CompareAndSwap(ctx, initial.Generation, next)
	if !errors.Is(writeErr, primaryErr) { t.Fatalf("primary failure lost: %v", writeErr) }
	if !errors.Is(writeErr, cleanupErr) { t.Fatalf("cleanup failure lost: %v", writeErr) }
	after, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	if !bytes.Equal(after, before) { t.Fatal("cleanup failure changed committed manifest") }
}

type failingWALManifestDirectoryV1 struct { syncErr error; closeErr error }
func (d failingWALManifestDirectoryV1) Sync() error { return d.syncErr }
func (d failingWALManifestDirectoryV1) Close() error { return d.closeErr }

func TestWALManifestV1DirectoryOpenSyncCloseFaultsAreDurabilityUncertain(t *testing.T) {
	for _, stage := range []string{"open", "sync", "close", "sync-and-close"} {
		t.Run(stage, func(t *testing.T) {
			ctx := context.Background()
			path := filepath.Join(t.TempDir(), "wal.manifest.json")
			store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(path)
			if err != nil { t.Fatal(err) }
			initial, err := store.Load(ctx); if err != nil { t.Fatal(err) }
			openErr := errors.New("injected directory open failure")
			syncErr := errors.New("injected directory sync failure")
			closeErr := errors.New("injected directory close failure")
			switch stage {
			case "open": store.openDirectory = func(string) (resourceRecoveryTaskConsumerWALManifestDirectoryV1, error) { return nil, openErr }
			case "sync": store.openDirectory = func(string) (resourceRecoveryTaskConsumerWALManifestDirectoryV1, error) { return failingWALManifestDirectoryV1{syncErr:syncErr}, nil }
			case "close": store.openDirectory = func(string) (resourceRecoveryTaskConsumerWALManifestDirectoryV1, error) { return failingWALManifestDirectoryV1{closeErr:closeErr}, nil }
			case "sync-and-close": store.openDirectory = func(string) (resourceRecoveryTaskConsumerWALManifestDirectoryV1, error) { return failingWALManifestDirectoryV1{syncErr:syncErr, closeErr:closeErr}, nil }
			}
			next := initial; next.Generation++
			writeErr := store.CompareAndSwap(ctx, initial.Generation, next)
			if !errors.Is(writeErr, ErrResourceRecoveryTaskConsumerWALManifestDurabilityUncertain) { t.Fatalf("expected uncertain durability, got %v", writeErr) }
			switch stage {
			case "open": if !errors.Is(writeErr, openErr) { t.Fatalf("open cause lost: %v", writeErr) }
			case "sync": if !errors.Is(writeErr, syncErr) { t.Fatalf("sync cause lost: %v", writeErr) }
			case "close": if !errors.Is(writeErr, closeErr) { t.Fatalf("close cause lost: %v", writeErr) }
			case "sync-and-close": if !errors.Is(writeErr, syncErr) || !errors.Is(writeErr, closeErr) { t.Fatalf("sync/close causes lost: %v", writeErr) }
			}
		})
	}
}


func TestWALManifestV1RejectsGapsAcrossSealedAndActiveHistory(t *testing.T) {
	sealed := func(id, name string, first, last uint64) ResourceRecoveryTaskConsumerWALSegmentV1 {
		return ResourceRecoveryTaskConsumerWALSegmentV1{
			ID: id, FileName: name, FirstSequence: first, LastSequence: last,
				FrameCount: last - first + 1, ByteSize: 64, SHA256: [32]byte{1},
				SealedAt: time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC),
		}
	}
	base := ResourceRecoveryTaskConsumerWALManifestV1{
		Version: resourceRecoveryTaskConsumerWALManifestVersionV1,
		Segments: []ResourceRecoveryTaskConsumerWALSegmentV1{
			sealed("segment-10", "segment-10.wal", 10, 12),
			sealed("segment-14", "segment-14.wal", 14, 15),
		},
	}
	if err := ValidateResourceRecoveryTaskConsumerWALManifestV1(base); err == nil {
		t.Fatal("manifest accepted a sequence gap between sealed segments")
	}

	base.Segments = []ResourceRecoveryTaskConsumerWALSegmentV1{
		sealed("segment-10", "segment-10.wal", 10, 12),
		sealed("segment-13", "segment-13.wal", 13, 13),
	}
	base.ActiveSegmentID = "active-15"
	base.ActiveFileName = "active-15.wal"
	base.ActiveFirstSequence = 15
	if err := ValidateResourceRecoveryTaskConsumerWALManifestV1(base); err == nil {
		t.Fatal("manifest accepted a sequence gap between sealed history and active segment")
	}

	base.ActiveSegmentID = "active-14"
	base.ActiveFileName = "active-14.wal"
	base.ActiveFirstSequence = 14
	if err := ValidateResourceRecoveryTaskConsumerWALManifestV1(base); err != nil {
		t.Fatalf("manifest rejected contiguous sealed and active history: %v", err)
	}
}


func TestWALManifestV1RejectsFrameCountRangeMismatch(t *testing.T) {
	base := ResourceRecoveryTaskConsumerWALManifestV1{
		Version: resourceRecoveryTaskConsumerWALManifestVersionV1,
		Segments: []ResourceRecoveryTaskConsumerWALSegmentV1{{
			ID: "segment-1", FileName: "segment-1.wal",
			FirstSequence: 10, LastSequence: 12, FrameCount: 2,
			ByteSize: 64, SHA256: [32]byte{1}, SealedAt: time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC),
		}},
		ActiveSegmentID: "active-2", ActiveFileName: "active-2.wal", ActiveFirstSequence: 13,
	}
	if err := ValidateResourceRecoveryTaskConsumerWALManifestV1(base); err == nil {
		t.Fatal("manifest accepted frame count 2 for inclusive sequence range 10-12")
	}
	base.Segments[0].FrameCount = 3
	if err := ValidateResourceRecoveryTaskConsumerWALManifestV1(base); err != nil {
		t.Fatalf("manifest rejected matching frame count: %v", err)
	}
	base.Segments[0].FirstSequence = 1
	base.Segments[0].LastSequence = ^uint64(0)
	base.Segments[0].FrameCount = ^uint64(0)
	base.ActiveSegmentID = ""
	base.ActiveFileName = ""
	base.ActiveFirstSequence = 0
	if err := ValidateResourceRecoveryTaskConsumerWALManifestV1(base); err != nil {
		t.Fatalf("manifest rejected the largest representable inclusive sequence range: %v", err)
	}
}

func TestWALManifestV1CASRetriesDirectorySyncAfterCommittedRename(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "wal.manifest.json")
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(path)
	if err != nil {
		t.Fatal(err)
	}
	initial, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	next := initial
	next.Generation++
	syncErr := errors.New("injected post-rename directory sync failure")
	calls := 0
	store.syncDirectory = func(string) error {
		calls++
		if calls == 1 {
			return syncErr
		}
		return nil
	}

	firstErr := store.CompareAndSwap(ctx, initial.Generation, next)
	if !errors.Is(firstErr, ErrResourceRecoveryTaskConsumerWALManifestDurabilityUncertain) {
		t.Fatalf("first CAS error=%v, want uncertain durability", firstErr)
	}
	if !errors.Is(firstErr, syncErr) {
		t.Fatalf("first CAS lost directory sync cause: %v", firstErr)
	}

	if err := store.CompareAndSwap(ctx, initial.Generation, next); err != nil {
		t.Fatalf("retry of already-installed CAS did not complete durability barrier: %v", err)
	}
	if calls != 2 {
		t.Fatalf("directory sync called %d times, want 2", calls)
	}
	persisted, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if persisted.Generation != next.Generation {
		t.Fatalf("persisted generation=%d, want %d", persisted.Generation, next.Generation)
	}
}

func TestWALManifestV1RejectsDuplicateJSONKeysBeforeCanonicalDecode(t *testing.T) {
	ctx := context.Background()
	tests := []struct { name, data string }{
		{name: "duplicate generation", data: `{"version":1,"generation":0,"generation":1,"segments":[]}`},
		{name: "duplicate nested segment identity", data: `{"version":1,"generation":0,"segments":[{"id":"first","i\u0064":"second"}]}`},
		{name: "escaped equivalent top-level key", data: `{"version":1,"generatio\u006e":0,"segments":[]}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "wal.manifest.json")
			store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(path)
			if err != nil { t.Fatalf("open manifest store: %v", err) }
			if err := os.WriteFile(path, []byte(tt.data), 0600); err != nil { t.Fatalf("write duplicate-key manifest: %v", err) }
			if _, err := store.Load(ctx); err == nil || !strings.Contains(err.Error(), "duplicate object key") {
				t.Fatalf("Load() error = %v, want duplicate object key rejection", err)
			}
		})
	}
}

func TestRejectDuplicateWALManifestJSONKeysV1AcceptsUniqueNestedManifest(t *testing.T) {
	data := []byte(`{"version":1,"generation":0,"segments":[],"active_segment_id":"active-a","active_file_name":"active.wal","active_first_sequence":1}`)
	if err := rejectDuplicateWALManifestJSONKeysV1(data); err != nil { t.Fatalf("unique manifest JSON rejected: %v", err) }
}

func TestWALManifestV1RejectsUnknownFieldsBeforeDigestUse(t *testing.T) {
	ctx := context.Background()
	fixtures := []string{
		`{"version":1,"generation":0,"segments":[],"unrecognized_generation":9}`,
		`{"version":1,"generation":0,"segments":[{"id":"s","file_name":"s.wal","first_sequence":1,"last_sequence":1,"frame_count":1,"byte_size":8,"sha256":[1],"sealed_at":"2026-12-07T00:00:00Z","unrecognized_identity":"other"}]}`,
	}
	for i, data := range fixtures {
		t.Run(fmt.Sprintf("fixture-%d", i), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "wal.manifest.json")
			store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(path)
			if err != nil { t.Fatal(err) }
			if err := os.WriteFile(path, []byte(data), 0600); err != nil { t.Fatal(err) }
			if _, err := store.Load(ctx); err == nil || !strings.Contains(err.Error(), "unknown field") {
				t.Fatalf("Load() error = %v, want unknown field rejection", err)
			}
		})
	}
}


func TestWALManifestV1InitializationLockReleaseErrorsArePropagated(t *testing.T) {
	releaseErr := errors.New("injected initialization lock release failure")
	primaryErr := errors.New("injected initialization failure")
	result := &FileResourceRecoveryTaskConsumerWALManifestStoreV1{}
	returnedErr := primaryErr

	finishWALManifestInitializationV1(func() error { return releaseErr }, &result, &returnedErr)

	if result != nil {
		t.Fatal("store was returned even though its initialization lock could not be released")
	}
	if !errors.Is(returnedErr, primaryErr) || !errors.Is(returnedErr, releaseErr) {
		t.Fatalf("initialization and lock release errors were not both preserved: %v", returnedErr)
	}
}


func TestWALManifestV1LockReleasePropagatesHandleCloseError(t *testing.T) {
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(t.TempDir(), "wal.manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	lockPath := store.path + ".lock"
	if err := os.Mkdir(lockPath, 0700); err != nil {
		t.Fatal(err)
	}
	ownedInfo, err := os.Lstat(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	closeErr := errors.New("injected lock handle close failure")
	removeCalls := 0
	got := releaseWALManifestLockV1(lockPath, ownedInfo, func() error { return closeErr }, func(path string) error {
		removeCalls++
		return os.Remove(path)
	})
	if !errors.Is(got, closeErr) {
		t.Fatalf("lock handle close error not propagated: %v", got)
	}
	// A failed handle close leaves ownership uncertain. The release path
	// must propagate the error and preserve the lock directory rather than
	// removing a path whose owned handle may still be live.
	if removeCalls != 0 {
		t.Fatalf("lock removal called %d times after handle close failure, want 0", removeCalls)
	}
	if info, err := os.Stat(lockPath); err != nil || !info.IsDir() {
		t.Fatalf("lock directory should remain after handle close failure: info=%v err=%v", info, err)
	}
}

func TestWALManifestV1LockReleaseDoesNotRemoveAfterHandleCloseError(t *testing.T) {
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(t.TempDir(), "wal.manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	lockPath := store.path + ".lock"
	if err := os.Mkdir(lockPath, 0700); err != nil {
		t.Fatal(err)
	}
	ownedInfo, err := os.Lstat(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	closeErr := errors.New("injected lock handle close failure")
	removeCalls := 0
	got := releaseWALManifestLockV1(lockPath, ownedInfo, func() error { return closeErr }, func(string) error {
		removeCalls++
		return nil
	})
	if !errors.Is(got, closeErr) {
		t.Fatalf("lock handle close error not preserved: %v", got)
	}
	if removeCalls != 0 {
		t.Fatalf("lock directory removal called %d times after close failure, want 0", removeCalls)
	}
	if info, err := os.Stat(lockPath); err != nil || !info.IsDir() {
		t.Fatalf("lock directory should remain after close failure: info=%v err=%v", info, err)
	}
}


func TestWALSegmentReadCloseErrorsAreJoined(t *testing.T) {
	primaryErr := errors.New("injected WAL segment read failure")
	closeErr := errors.New("injected WAL segment close failure")
	got := joinWALSegmentReadCloseErrorV1(fmt.Errorf("read WAL segment: %w", primaryErr), closeErr)
	if !errors.Is(got, primaryErr) || !errors.Is(got, closeErr) {
		t.Fatalf("read and close failures were not both preserved: %v", got)
	}
}

func TestWALSegmentReadCloseErrorsPreservePrimaryWithoutCloseFailure(t *testing.T) {
	primaryErr := errors.New("injected WAL segment stat failure")
	got := joinWALSegmentReadCloseErrorV1(primaryErr, nil)
	if !errors.Is(got, primaryErr) {
		t.Fatalf("primary read failure was lost: %v", got)
	}
	if got != primaryErr {
		t.Fatalf("unexpected wrapped error without close failure: %v", got)
	}
}


func TestWALSegmentDigestJoinsReadAndCloseErrors(t *testing.T) {
	readErr := errors.New("injected WAL digest read failure")
	closeErr := errors.New("injected WAL digest close failure")
	reader := &failingWALSegmentReaderV1{err: readErr}
	closeCalls := 0
	_, _, got := digestWALSegmentReaderV1(reader, func() error {
		closeCalls++
		return closeErr
	})
	if !errors.Is(got, readErr) || !errors.Is(got, closeErr) {
		t.Fatalf("digest read and close errors were not both preserved: %v", got)
	}
	if closeCalls != 1 {
		t.Fatalf("close called %d times, want exactly once", closeCalls)
	}
}

func TestWALSegmentDigestPropagatesCloseErrorAfterSuccessfulRead(t *testing.T) {
	closeErr := errors.New("injected WAL digest close failure")
	closeCalls := 0
	_, _, got := digestWALSegmentReaderV1(strings.NewReader("sealed-segment"), func() error {
		closeCalls++
		return closeErr
	})
	if !errors.Is(got, closeErr) {
		t.Fatalf("digest close error not propagated: %v", got)
	}
	if closeCalls != 1 {
		t.Fatalf("close called %d times, want exactly once", closeCalls)
	}
}

type failingWALSegmentReaderV1 struct { err error }

func (r *failingWALSegmentReaderV1) Read([]byte) (int, error) { return 0, r.err }


func TestWALManifestV1FailedAcquisitionCleanupPreservesReplacementDirectory(t *testing.T) {
	parent := t.TempDir()
	lockPath := filepath.Join(parent, "manifest.lock")
	if err := os.Mkdir(lockPath, 0700); err != nil { t.Fatal(err) }
	ownedInfo, err := os.Lstat(lockPath)
	if err != nil { t.Fatal(err) }
	// Keep the original directory alive under another name while installing
	// the replacement. Removing it first can immediately recycle the native
	// file ID on Windows-compatible filesystems, making SameFile report a
	// false identity match for the replacement.
	ownedPath := filepath.Join(parent, "manifest.lock.owned")
	if err := os.Rename(lockPath, ownedPath); err != nil { t.Fatal(err) }
	if err := os.Mkdir(lockPath, 0700); err != nil { t.Fatal(err) }
	replacementInfo, err := os.Lstat(lockPath)
	if err != nil { t.Fatal(err) }
	if os.SameFile(ownedInfo, replacementInfo) {
		t.Skip("filesystem does not distinguish simultaneously existing directory identities")
	}
	removeCalls := 0
	got := removeOwnedWALManifestLockDirectoryV1(lockPath, ownedInfo, func(path string) error {
		removeCalls++
		return os.Remove(path)
	})
	if got == nil || !strings.Contains(got.Error(), "replaced") {
		t.Fatalf("cleanup error = %v, want replacement ownership refusal", got)
	}
	if removeCalls != 0 {
		t.Fatalf("remove called %d times for a replacement directory, want 0", removeCalls)
	}
	if info, err := os.Stat(lockPath); err != nil || !info.IsDir() {
		t.Fatalf("replacement lock directory was removed: info=%v err=%v", info, err)
	}
}

func TestWALManifestV1FailedAcquisitionCleanupRemovesOwnedDirectory(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "manifest.lock")
	if err := os.Mkdir(lockPath, 0700); err != nil { t.Fatal(err) }
	ownedInfo, err := os.Lstat(lockPath)
	if err != nil { t.Fatal(err) }
	if err := removeOwnedWALManifestLockDirectoryV1(lockPath, ownedInfo, os.Remove); err != nil {
		t.Fatalf("cleanup of owned lock directory failed: %v", err)
	}
	if _, err := os.Stat(lockPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("owned lock directory remains after cleanup: %v", err)
	}
}


type fakeWALManifestReaderV1 struct {
	reader *bytes.Reader
	info os.FileInfo
	statErr error
	chmodErr error
	readErr error
	closeErr error
	closeCalls int
	chmodCalls int
}

func (f *fakeWALManifestReaderV1) Read(p []byte) (int, error) {
	if f.readErr != nil { return 0, f.readErr }
	return f.reader.Read(p)
}
func (f *fakeWALManifestReaderV1) Stat() (os.FileInfo, error) { return f.info, f.statErr }
func (f *fakeWALManifestReaderV1) Chmod(os.FileMode) error { f.chmodCalls++; return f.chmodErr }
func (f *fakeWALManifestReaderV1) Close() error { f.closeCalls++; return f.closeErr }

func TestReadWALManifestFileV1AggregatesReadAndCloseErrors(t *testing.T) {
	manifestPath := filepath.Join(t.TempDir(), "manifest.json")
	if err := os.WriteFile(manifestPath, []byte("manifest"), 0600); err != nil { t.Fatal(err) }
	info, err := os.Stat(manifestPath)
	if err != nil { t.Fatal(err) }
	readErr := errors.New("injected manifest read error")
	closeErr := errors.New("injected manifest close error")
	file := &fakeWALManifestReaderV1{reader: bytes.NewReader(nil), info: info, readErr: readErr, closeErr: closeErr}
	_, got := readWALManifestFileV1(file)
	if !errors.Is(got, readErr) || !errors.Is(got, closeErr) {
		t.Fatalf("read and close errors were not both preserved: %v", got)
	}
	if file.closeCalls != 1 { t.Fatalf("close called %d times, want 1", file.closeCalls) }
}

func TestReadWALManifestFileV1ClosesAfterStatOrChmodFailure(t *testing.T) {
	manifestPath := filepath.Join(t.TempDir(), "manifest.json")
	if err := os.WriteFile(manifestPath, []byte("manifest"), 0600); err != nil { t.Fatal(err) }
	info, err := os.Stat(manifestPath)
	if err != nil { t.Fatal(err) }
	statErr := errors.New("injected manifest stat error")
	chmodErr := errors.New("injected manifest chmod error")
	for _, tt := range []struct {
		name string
		statErr error
		chmodErr error
		want error
	}{
		{name: "stat", statErr: statErr, want: statErr},
		{name: "chmod", chmodErr: chmodErr, want: chmodErr},
	} {
		t.Run(tt.name, func(t *testing.T) {
			file := &fakeWALManifestReaderV1{reader: bytes.NewReader([]byte("manifest")), info: info, statErr: tt.statErr, chmodErr: tt.chmodErr}
			_, got := readWALManifestFileV1(file)
			if !errors.Is(got, tt.want) { t.Fatalf("error=%v, want %v", got, tt.want) }
			if file.closeCalls != 1 { t.Fatalf("close called %d times, want 1", file.closeCalls) }
		})
	}
}

type walManifestFileInfoSizeOverrideV1 struct {
	os.FileInfo
	size int64
}

func (i walManifestFileInfoSizeOverrideV1) Size() int64 { return i.size }

func TestWALManifestLoadRejectsPathReplacementBetweenLstatAndOpen(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "manifest.json")
	replacementPath := filepath.Join(dir, "replacement.json")
	displacedPath := filepath.Join(dir, "displaced-original.json")
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(path)
	if err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	replacement := []byte(`{"version":1,"generation":99,"segments":[]}`)
	if err := os.WriteFile(replacementPath, replacement, 0600); err != nil {
		t.Fatal(err)
	}
	replacementInfo, err := os.Lstat(replacementPath)
	if err != nil { t.Fatal(err) }
	// Force the identity comparison to report the distinct replacement
	// deterministically. Windows/Cygwin FileInfo snapshots can alias after
	// rename even when both files were distinct before the operation.
	sameFileCompared := false
	store.sameFile = func(_, _ os.FileInfo) bool {
		sameFileCompared = true
		return false
	}
	store.openManifestFile = func(openPath string) (resourceRecoveryTaskConsumerWALManifestReaderV1, error) {
		// Simulate another actor replacing the pathname after loadUnlocked's
		// Lstat but before Open resolves it. Return the replacement's known
		// FileInfo through the reader seam so the test remains deterministic
		// on Windows-compatible filesystems with unstable SameFile semantics.
		if err := os.Rename(openPath, displacedPath); err != nil {
			return nil, err
		}
		if err := os.Rename(replacementPath, openPath); err != nil {
			return nil, err
		}
		// Use the FileInfo captured while both paths existed. That snapshot
		// proves the replacement is a distinct inode before the rename; a
		// post-rename Lstat can report unstable file IDs on Windows/Cygwin.
		return &fakeWALManifestReaderV1{
			reader: bytes.NewReader(replacement),
			info: replacementInfo,
		}, nil
	}
	if _, err := store.loadUnlocked(); err == nil || !strings.Contains(err.Error(), "changed identity while opening") {
		t.Fatalf("loadUnlocked error=%v, want path identity replacement rejection", err)
	}
	if !sameFileCompared {
		t.Fatal("loadUnlocked did not consult the injected file identity comparator")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("replacement path should remain present for diagnosis: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, replacement) {
		t.Fatalf("replacement file was modified: %q", data)
	}
	if bytes.Equal(data, original) {
		t.Fatal("test did not install the replacement file")
	}
}

func TestWALManifestLoadRejectsSymlinkPath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "manifest.json")
	target := filepath.Join(dir, "target.json")
	if err := os.WriteFile(target, []byte(`{"version":1,"generation":0,"segments":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	store := &FileResourceRecoveryTaskConsumerWALManifestStoreV1{path: path}
	if _, err := store.loadUnlocked(); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("loadUnlocked error=%v, want symlink rejection", err)
	}
}

func TestReadWALManifestFileV1BoundsManifestSize(t *testing.T) {
	manifestPath := filepath.Join(t.TempDir(), "manifest.json")
	if err := os.WriteFile(manifestPath, []byte("manifest"), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	oversized := bytes.Repeat([]byte("x"), int(resourceRecoveryTaskConsumerWALManifestMaxBytesV1+1))
	for _, tt := range []struct {
		name string
		info os.FileInfo
		data []byte
	}{
		{name: "declared size", info: walManifestFileInfoSizeOverrideV1{FileInfo: info, size: resourceRecoveryTaskConsumerWALManifestMaxBytesV1 + 1}},
		{name: "file grows after stat", info: info, data: oversized},
	} {
		t.Run(tt.name, func(t *testing.T) {
			file := &fakeWALManifestReaderV1{reader: bytes.NewReader(tt.data), info: tt.info}
			got, readErr := readWALManifestFileV1(file)
			if readErr == nil || !strings.Contains(readErr.Error(), "exceeds maximum size") {
				t.Fatalf("read error=%v, want bounded-size rejection", readErr)
			}
			if len(got) != 0 {
				t.Fatalf("oversized manifest returned %d bytes", len(got))
			}
			if file.closeCalls != 1 {
				t.Fatalf("close called %d times, want 1", file.closeCalls)
			}
			if tt.name == "declared size" && file.chmodCalls != 0 {
				t.Fatalf("Chmod called %d times before rejecting declared size, want 0", file.chmodCalls)
			}
			if tt.name == "file grows after stat" && file.reader.Len() != 0 {
				t.Fatalf("reader retained %d bytes after bounded detection read", file.reader.Len())
			}
		})
	}
}

func TestReadWALManifestFileV1RejectsNonRegularFile(t *testing.T) {
	info, err := os.Stat(t.TempDir())
	if err != nil { t.Fatal(err) }
	file := &fakeWALManifestReaderV1{reader: bytes.NewReader(nil), info: info}
	_, got := readWALManifestFileV1(file)
	if got == nil || !strings.Contains(got.Error(), "not a regular file") {
		t.Fatalf("error=%v, want non-regular file rejection", got)
	}
	if file.chmodCalls != 0 { t.Fatalf("Chmod called %d times for directory, want 0", file.chmodCalls) }
	if file.closeCalls != 1 { t.Fatalf("close called %d times, want 1", file.closeCalls) }
}


type namedWALManifestTempFileV1 struct {
	resourceRecoveryTaskConsumerWALManifestTempFileV1
	name string
}

func (f namedWALManifestTempFileV1) Name() string { return f.name }

func TestWALManifestWriteAtomicRejectsUnsafeTempPaths(t *testing.T) {
	for _, tt := range []struct {
		name string
		path func(dir, destination string) string
	}{
		{name: "empty", path: func(string, string) string { return "" }},
		{name: "outside directory", path: func(_, _ string) string { return filepath.Join(os.TempDir(), "outside-wal-manifest.tmp") }},
		{name: "destination alias", path: func(_, destination string) string { return destination }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			destination := filepath.Join(dir, "manifest.json")
			original := []byte("existing manifest")
			if err := os.WriteFile(destination, original, 0600); err != nil { t.Fatal(err) }
			store := &FileResourceRecoveryTaskConsumerWALManifestStoreV1{path: destination}
			var tempPath string
			store.createTemp = func(dir, pattern string) (resourceRecoveryTaskConsumerWALManifestTempFileV1, error) {
				file, err := os.CreateTemp(dir, pattern)
				if err != nil { return nil, err }
				tempPath = file.Name()
				return namedWALManifestTempFileV1{resourceRecoveryTaskConsumerWALManifestTempFileV1: file, name: tt.path(dir, destination)}, nil
			}
			store.renameFile = os.Rename
			store.removeFile = os.Remove
			if err := store.writeAtomic(NewResourceRecoveryTaskConsumerWALManifestV1()); err == nil {
				t.Fatal("writeAtomic succeeded with an unsafe temp path")
			}
			got, err := os.ReadFile(destination)
			if err != nil { t.Fatal(err) }
			if !bytes.Equal(got, original) { t.Fatalf("destination changed: %q", got) }
			if _, err := os.Stat(tempPath); err != nil { t.Fatalf("created temp file was unexpectedly removed: %v", err) }
			if err := os.Remove(tempPath); err != nil { t.Fatal(err) }
		})
	}
}


func TestWALManifestWriteAtomicRejectsTempPathIdentityMismatch(t *testing.T) {
	dir := t.TempDir()
	destination := filepath.Join(dir, "manifest.json")
	original := []byte("preserve manifest")
	if err := os.WriteFile(destination, original, 0600); err != nil { t.Fatal(err) }
	store := &FileResourceRecoveryTaskConsumerWALManifestStoreV1{path: destination}
	var createdTemp string
	var aliasPath string
	store.createTemp = func(dir, pattern string) (resourceRecoveryTaskConsumerWALManifestTempFileV1, error) {
		file, err := os.CreateTemp(dir, pattern)
		if err != nil { return nil, err }
		createdTemp = file.Name()
		alias, err := os.CreateTemp(dir, "alias-*.tmp")
		if err != nil { _ = file.Close(); return nil, err }
		aliasPath = alias.Name()
		if err := alias.Close(); err != nil { _ = file.Close(); return nil, err }
		return namedWALManifestTempFileV1{resourceRecoveryTaskConsumerWALManifestTempFileV1: file, name: aliasPath}, nil
	}
	store.renameFile = os.Rename
	store.removeFile = os.Remove
	if err := store.writeAtomic(NewResourceRecoveryTaskConsumerWALManifestV1()); err == nil {
		t.Fatal("writeAtomic succeeded when Name did not identify the opened temp file")
	}
	got, err := os.ReadFile(destination)
	if err != nil { t.Fatal(err) }
	if !bytes.Equal(got, original) { t.Fatalf("destination changed: %q", got) }
	if _, err := os.Stat(createdTemp); err != nil { t.Fatalf("opened temp file was unexpectedly removed: %v", err) }
	if err := os.Remove(createdTemp); err != nil { t.Fatal(err) }
	if err := os.Remove(aliasPath); err != nil { t.Fatal(err) }
}


func TestWALManifestWriteAtomicCleanupPreservesReplacedTempPath(t *testing.T) {
	dir := t.TempDir()
	destination := filepath.Join(dir, "manifest.json")
	store := &FileResourceRecoveryTaskConsumerWALManifestStoreV1{path: destination}
	var tempPath string
	replacement := []byte("replacement owned by another actor")
	store.createTemp = func(dir, pattern string) (resourceRecoveryTaskConsumerWALManifestTempFileV1, error) {
		file, err := os.CreateTemp(dir, pattern)
		if err != nil { return nil, err }
		tempPath = file.Name()
		return file, nil
	}
	primaryErr := errors.New("injected rename failure")
	store.renameFile = func(_, _ string) error {
		if err := os.Remove(tempPath); err != nil { return err }
		if err := os.WriteFile(tempPath, replacement, 0600); err != nil { return err }
		return primaryErr
	}
	store.removeFile = os.Remove
	got := store.writeAtomic(NewResourceRecoveryTaskConsumerWALManifestV1())
	if !errors.Is(got, primaryErr) { t.Fatalf("error=%v, want primary rename error", got) }
	if !strings.Contains(got.Error(), "file identity changed") { t.Fatalf("error=%v, want ownership cleanup refusal", got) }
	data, err := os.ReadFile(tempPath)
	if err != nil { t.Fatal(err) }
	if !bytes.Equal(data, replacement) { t.Fatalf("replacement temp path was removed or changed: %q", data) }
}


type replacePathAfterWALManifestTempStatV1 struct {
	resourceRecoveryTaskConsumerWALManifestTempFileV1
	name string
	replacement []byte
	closed bool
}

func (f *replacePathAfterWALManifestTempStatV1) Name() string { return f.name }
func (f *replacePathAfterWALManifestTempStatV1) Stat() (os.FileInfo, error) {
	info, err := f.resourceRecoveryTaskConsumerWALManifestTempFileV1.Stat()
	if err != nil { return nil, err }
	// Windows forbids unlinking an open file. Close the original handle before
	// replacing the pathname so the identity-race fixture behaves on all OSes.
	if err := f.resourceRecoveryTaskConsumerWALManifestTempFileV1.Close(); err != nil {
		f.closed = true
		return nil, err
	}
	f.closed = true
	if err := os.Remove(f.name); err != nil { return nil, err }
	if err := os.WriteFile(f.name, f.replacement, 0600); err != nil { return nil, err }
	return info, nil
}
func (f *replacePathAfterWALManifestTempStatV1) Close() error {
	if f.closed { return nil }
	f.closed = true
	return f.resourceRecoveryTaskConsumerWALManifestTempFileV1.Close()
}

func TestWALManifestWriteAtomicPreservesReplacementDuringInitialIdentityCheck(t *testing.T) {
	dir := t.TempDir()
	destination := filepath.Join(dir, "manifest.json")
	replacement := []byte("replacement during identity check")
	var tempPath string
	store := &FileResourceRecoveryTaskConsumerWALManifestStoreV1{path: destination}
	store.createTemp = func(dir, pattern string) (resourceRecoveryTaskConsumerWALManifestTempFileV1, error) {
		file, err := os.CreateTemp(dir, pattern)
		if err != nil { return nil, err }
		tempPath = file.Name()
		return &replacePathAfterWALManifestTempStatV1{resourceRecoveryTaskConsumerWALManifestTempFileV1:file, name:tempPath, replacement:replacement}, nil
	}
	store.renameFile = os.Rename
	store.removeFile = os.Remove
	got := store.writeAtomic(NewResourceRecoveryTaskConsumerWALManifestV1())
	if got == nil || !strings.Contains(got.Error(), "does not identify the opened regular file") {
		t.Fatalf("error=%v, want initial identity mismatch", got)
	}
	data, err := os.ReadFile(tempPath)
	if err != nil { t.Fatal(err) }
	if !bytes.Equal(data, replacement) { t.Fatalf("replacement was removed or changed: %q", data) }
}


type replacePathAndFailCloseWALManifestTempV1 struct {
	*replacePathAfterWALManifestTempStatV1
	closeErr error
}

func (f replacePathAndFailCloseWALManifestTempV1) Close() error {
	if err := f.replacePathAfterWALManifestTempStatV1.Close(); err != nil {
		return err
	}
	return f.closeErr
}

func TestWALManifestWriteAtomicPreservesReplacementAndCloseErrorOnInitialIdentityMismatch(t *testing.T) {
	dir := t.TempDir()
	destination := filepath.Join(dir, "manifest.json")
	tempPath := ""
	replacement := []byte("replacement survives identity failure and close failure")
	closeErr := errors.New("injected temp close failure")
	store := &FileResourceRecoveryTaskConsumerWALManifestStoreV1{path: destination}
	store.createTemp = func(dir, pattern string) (resourceRecoveryTaskConsumerWALManifestTempFileV1, error) {
		file, err := os.CreateTemp(dir, pattern)
		if err != nil {
			return nil, err
		}
		tempPath = file.Name()
		return replacePathAndFailCloseWALManifestTempV1{
			replacePathAfterWALManifestTempStatV1: &replacePathAfterWALManifestTempStatV1{
				resourceRecoveryTaskConsumerWALManifestTempFileV1: file,
				name: tempPath,
				replacement: replacement,
			},
			closeErr: closeErr,
		}, nil
	}
	store.renameFile = os.Rename
	store.removeFile = os.Remove

	got := store.writeAtomic(NewResourceRecoveryTaskConsumerWALManifestV1())
	if got == nil || !strings.Contains(got.Error(), "does not identify the opened regular file") {
		t.Fatalf("error=%v, want initial identity mismatch", got)
	}
	if !errors.Is(got, closeErr) {
		t.Fatalf("error=%v, want close failure to be preserved", got)
	}
	data, err := os.ReadFile(tempPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, replacement) {
		t.Fatalf("replacement temp path was removed or changed: %q", data)
	}
}


type failWALManifestTempStatAndCloseV1 struct {
	resourceRecoveryTaskConsumerWALManifestTempFileV1
	statErr error
	closeErr error
}

func (f failWALManifestTempStatAndCloseV1) Stat() (os.FileInfo, error) {
	return nil, f.statErr
}

func (f failWALManifestTempStatAndCloseV1) Close() error {
	if err := f.resourceRecoveryTaskConsumerWALManifestTempFileV1.Close(); err != nil {
		return err
	}
	return f.closeErr
}

func TestWALManifestWriteAtomicPreservesStatAndCloseErrorsWithoutUnsafeCleanup(t *testing.T) {
	dir := t.TempDir()
	destination := filepath.Join(dir, "manifest.json")
	tempPath := ""
	statErr := errors.New("injected temp handle stat failure")
	closeErr := errors.New("injected temp handle close failure")
	store := &FileResourceRecoveryTaskConsumerWALManifestStoreV1{path: destination}
	store.createTemp = func(dir, pattern string) (resourceRecoveryTaskConsumerWALManifestTempFileV1, error) {
		file, err := os.CreateTemp(dir, pattern)
		if err != nil {
			return nil, err
		}
		tempPath = file.Name()
		return failWALManifestTempStatAndCloseV1{
			resourceRecoveryTaskConsumerWALManifestTempFileV1: file,
			statErr: statErr,
			closeErr: closeErr,
		}, nil
	}
	store.renameFile = os.Rename
	store.removeFile = os.Remove

	got := store.writeAtomic(NewResourceRecoveryTaskConsumerWALManifestV1())
	if !errors.Is(got, statErr) {
		t.Fatalf("error=%v, want temp Stat failure", got)
	}
	if !errors.Is(got, closeErr) {
		t.Fatalf("error=%v, want temp Close failure to be preserved", got)
	}
	if _, err := os.Stat(tempPath); err != nil {
		t.Fatalf("temp path was removed without a verified opened-file identity: %v", err)
	}
	if err := os.Remove(tempPath); err != nil {
		t.Fatal(err)
	}
}


type removeWALManifestTempPathOnStatV1 struct {
	resourceRecoveryTaskConsumerWALManifestTempFileV1
	path string
	closeErr error
	closed bool
}

func (f *removeWALManifestTempPathOnStatV1) Stat() (os.FileInfo, error) {
	info, err := f.resourceRecoveryTaskConsumerWALManifestTempFileV1.Stat()
	if err != nil {
		return nil, err
	}
	// Windows does not permit unlinking an open file. Close the handle before
	// removing its pathname so this race fixture is portable across platforms.
	if err := f.resourceRecoveryTaskConsumerWALManifestTempFileV1.Close(); err != nil {
		f.closed = true
		return nil, err
	}
	f.closed = true
	if err := os.Remove(f.path); err != nil {
		return nil, err
	}
	return info, nil
}

func (f *removeWALManifestTempPathOnStatV1) Close() error {
	if !f.closed {
		f.closed = true
		if err := f.resourceRecoveryTaskConsumerWALManifestTempFileV1.Close(); err != nil {
			return err
		}
	}
	return f.closeErr
}

func TestWALManifestWriteAtomicJoinsMissingTempPathAndCloseFailures(t *testing.T) {
	dir := t.TempDir()
	destination := filepath.Join(dir, "manifest.json")
	var tempPath string
	closeErr := errors.New("injected temp close failure after path disappearance")
	store := &FileResourceRecoveryTaskConsumerWALManifestStoreV1{path: destination}
	removeCalls := 0
	store.createTemp = func(dir, pattern string) (resourceRecoveryTaskConsumerWALManifestTempFileV1, error) {
		file, err := os.CreateTemp(dir, pattern)
		if err != nil {
			return nil, err
		}
		tempPath = file.Name()
		return &removeWALManifestTempPathOnStatV1{
			resourceRecoveryTaskConsumerWALManifestTempFileV1: file,
			path: tempPath,
			closeErr: closeErr,
		}, nil
	}
	store.renameFile = os.Rename
	store.removeFile = func(path string) error {
		removeCalls++
		return os.Remove(path)
	}
	got := store.writeAtomic(NewResourceRecoveryTaskConsumerWALManifestV1())
	if got == nil || !strings.Contains(got.Error(), "stat WAL manifest temp path") {
		t.Fatalf("error=%v, want missing temp path failure", got)
	}
	if !errors.Is(got, os.ErrNotExist) {
		t.Fatalf("error=%v, want os.ErrNotExist to remain discoverable", got)
	}
	if !errors.Is(got, closeErr) {
		t.Fatalf("error=%v, want close failure to be preserved", got)
	}
	if removeCalls != 0 {
		t.Fatalf("cleanup remove called %d times for an already-missing path, want 0", removeCalls)
	}
	if _, err := os.Stat(tempPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temp path unexpectedly reappeared: %v", err)
	}
}


type failWALManifestTempChmodAndCloseV1 struct {
	resourceRecoveryTaskConsumerWALManifestTempFileV1
	chmodErr error
	closeErr error
}

func (f failWALManifestTempChmodAndCloseV1) Chmod(os.FileMode) error {
	return f.chmodErr
}

func (f failWALManifestTempChmodAndCloseV1) Close() error {
	if err := f.resourceRecoveryTaskConsumerWALManifestTempFileV1.Close(); err != nil {
		return err
	}
	return f.closeErr
}

func TestWALManifestWriteAtomicJoinsPrimaryCloseAndCleanupErrors(t *testing.T) {
	dir := t.TempDir()
	destination := filepath.Join(dir, "manifest.json")
	chmodErr := errors.New("injected temp chmod failure")
	closeErr := errors.New("injected temp close failure")
	cleanupErr := errors.New("injected temp cleanup failure")
	store := &FileResourceRecoveryTaskConsumerWALManifestStoreV1{path: destination}
	store.createTemp = func(dir, pattern string) (resourceRecoveryTaskConsumerWALManifestTempFileV1, error) {
		file, err := os.CreateTemp(dir, pattern)
		if err != nil {
			return nil, err
		}
		return failWALManifestTempChmodAndCloseV1{
			resourceRecoveryTaskConsumerWALManifestTempFileV1: file,
			chmodErr: chmodErr,
			closeErr: closeErr,
		}, nil
	}
	store.renameFile = os.Rename
	store.removeFile = func(string) error { return cleanupErr }

	got := store.writeAtomic(NewResourceRecoveryTaskConsumerWALManifestV1())
	for name, want := range map[string]error{
		"primary chmod": chmodErr,
		"close": closeErr,
		"cleanup": cleanupErr,
	} {
		if !errors.Is(got, want) {
			t.Errorf("error=%v, want %s failure to remain discoverable", got, name)
		}
	}
}


func TestWALManifestAcquireLockPreservesContextCancellationCause(t *testing.T) {
	dir := t.TempDir()
	store := &FileResourceRecoveryTaskConsumerWALManifestStoreV1{
		path: filepath.Join(dir, "manifest.json"),
	}
	if err := os.Mkdir(store.path+".lock", 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	unlock, err := store.acquireLock(ctx)
	if unlock != nil {
		t.Fatal("acquireLock returned an unlock function while the lock was held")
	}
	if !errors.Is(err, ErrResourceRecoveryTaskConsumerWALManifestLocked) {
		t.Fatalf("error=%v, want WAL manifest locked sentinel", err)
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error=%v, want context cancellation cause to remain discoverable", err)
	}
	if !strings.Contains(err.Error(), store.path+".lock") {
		t.Fatalf("error=%v, want stale lock path for operator diagnosis", err)
	}
	if info, statErr := os.Stat(store.path+".lock"); statErr != nil || !info.IsDir() {
		t.Fatalf("contended lock directory must be preserved: info=%v err=%v", info, statErr)
	}
}


func TestWALManifestAcquireLockRejectsNonDirectoryLockPath(t *testing.T) {
	for _, kind := range []string{"regular file", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			store := &FileResourceRecoveryTaskConsumerWALManifestStoreV1{
				path: filepath.Join(dir, "manifest.json"),
			}
			lockPath := store.path + ".lock"
			switch kind {
			case "regular file":
				if err := os.WriteFile(lockPath, []byte("not a lock directory"), 0600); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				target := filepath.Join(dir, "target")
				if err := os.Mkdir(target, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, lockPath); err != nil {
					t.Skipf("symlink unavailable: %v", err)
				}
			}
			unlock, err := store.acquireLock(context.Background())
			if unlock != nil {
				t.Fatal("acquireLock returned unlock for a non-directory path")
			}
			if err == nil || !strings.Contains(err.Error(), "not a real directory") {
				t.Fatalf("error=%v, want immediate non-directory path error", err)
			}
			if _, statErr := os.Lstat(lockPath); statErr != nil {
				t.Fatalf("invalid lock path was modified: %v", statErr)
			}
		})
	}
}

func TestWALManifestV1LockReleaseJoinsOwnershipRefusalAndHandleCloseError(t *testing.T) {
	dir := t.TempDir()
	lockPath := filepath.Join(dir, "manifest.lock")
	replacedPath := lockPath + ".owned"
	if err := os.Mkdir(lockPath, 0700); err != nil {
		t.Fatal(err)
	}
	ownedInfo, err := os.Lstat(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(lockPath, replacedPath); err != nil {
		t.Fatal(err)
	}
	replacement := []byte("replacement lock path owned by another actor")
	if err := os.WriteFile(lockPath, replacement, 0600); err != nil {
		t.Fatal(err)
	}
	closeErr := errors.New("injected owned lock handle close failure")
	closeCalls := 0
	got := releaseWALManifestLockWithOpsV1(lockPath, ownedInfo, func(path string) (os.FileInfo, error) {
		return os.Lstat(path)
	}, func() error {
		closeCalls++
		return closeErr
	}, os.Remove)
	if got == nil || !strings.Contains(got.Error(), "ownership changed") {
		t.Fatalf("error=%v, want ownership refusal", got)
	}
	if !errors.Is(got, closeErr) {
		t.Fatalf("error=%v, want owned handle close failure to be preserved", got)
	}
	if closeCalls != 1 {
		t.Fatalf("owned handle close called %d times, want exactly once", closeCalls)
	}
	gotReplacement, readErr := os.ReadFile(lockPath)
	if readErr != nil || !bytes.Equal(gotReplacement, replacement) {
		t.Fatalf("replacement lock path was removed or changed: contents=%q err=%v", gotReplacement, readErr)
	}
}


func TestWALManifestAcquireLockPreservesContextDeadlineCause(t *testing.T) {
	dir := t.TempDir()
	store := &FileResourceRecoveryTaskConsumerWALManifestStoreV1{
		path: filepath.Join(dir, "manifest.json"),
	}
	if err := os.Mkdir(store.path+".lock", 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()

	unlock, err := store.acquireLock(ctx)
	if unlock != nil {
		t.Fatal("acquireLock returned an unlock function while the lock was held")
	}
	if !errors.Is(err, ErrResourceRecoveryTaskConsumerWALManifestLocked) {
		t.Fatalf("error=%v, want WAL manifest locked sentinel", err)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error=%v, want context deadline cause to remain discoverable", err)
	}
}


func TestWALManifestV1CompletesPendingDurabilityBeforeNextGenerationCAS(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "wal.manifest.json")
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(path)
	if err != nil {
		t.Fatal(err)
	}
	initial, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	first := initial
	first.Generation++
	firstSyncErr := errors.New("injected first-generation directory sync failure")
	syncCalls := 0
	store.syncDirectory = func(string) error {
		syncCalls++
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		var onDisk ResourceRecoveryTaskConsumerWALManifestV1
		if decodeErr := json.Unmarshal(data, &onDisk); decodeErr != nil {
			return decodeErr
		}
		switch syncCalls {
		case 1:
			if onDisk.Generation != first.Generation {
				t.Fatalf("first sync observed generation %d, want %d", onDisk.Generation, first.Generation)
			}
			return firstSyncErr
		case 2:
			if onDisk.Generation != first.Generation {
				t.Fatalf("pending durability barrier ran after next rename: observed generation %d, want %d", onDisk.Generation, first.Generation)
			}
		case 3:
			if onDisk.Generation != first.Generation+1 {
				t.Fatalf("second generation sync observed generation %d, want %d", onDisk.Generation, first.Generation+1)
			}
		}
		return nil
	}
	if err := store.CompareAndSwap(ctx, initial.Generation, first); !errors.Is(err, firstSyncErr) {
		t.Fatalf("first CAS error=%v, want injected sync failure", err)
	}

	second := first
	second.Generation++
	if err := store.CompareAndSwap(ctx, first.Generation, second); err != nil {
		t.Fatalf("next-generation CAS failed after pending durability was recovered: %v", err)
	}
	if syncCalls != 3 {
		t.Fatalf("directory sync called %d times, want 3 (initial failure, recovery barrier, next commit)", syncCalls)
	}
	persisted, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if persisted.Generation != second.Generation {
		t.Fatalf("persisted generation=%d, want %d", persisted.Generation, second.Generation)
	}
}


func TestWALManifestV1RecoversStalePendingDurabilityAfterOtherStoreCommit(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "wal.manifest.json")
	firstStore, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(path)
	if err != nil {
		t.Fatal(err)
	}
	secondStore, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(path)
	if err != nil {
		t.Fatal(err)
	}
	initial, err := firstStore.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	first := initial
	first.Generation++
	syncFailure := errors.New("first store directory sync failure")
	firstStore.syncDirectory = func(string) error { return syncFailure }
	if err := firstStore.CompareAndSwap(ctx, initial.Generation, first); !errors.Is(err, syncFailure) {
		t.Fatalf("first store CAS error=%v, want injected sync failure", err)
	}

	second := first
	second.Generation++
	if err := secondStore.CompareAndSwap(ctx, first.Generation, second); err != nil {
		t.Fatalf("second store could not commit after first store's uncertain durability: %v", err)
	}

	third := second
	third.Generation++
	recoverySyncCalls := 0
	firstStore.syncDirectory = func(string) error {
		recoverySyncCalls++
		return nil
	}
	if err := firstStore.CompareAndSwap(ctx, second.Generation, third); err != nil {
		t.Fatalf("first store did not recover stale pending durability before next CAS: %v", err)
	}
	if recoverySyncCalls != 2 {
		t.Fatalf("first store directory sync called %d times, want 2 (recover current directory state, persist next generation)", recoverySyncCalls)
	}
	persisted, err := secondStore.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if persisted.Generation != third.Generation {
		t.Fatalf("persisted generation=%d, want %d", persisted.Generation, third.Generation)
	}
}


func TestWALManifestV1RetainsPendingDurabilityAcrossRepeatedBarrierFailures(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "wal.manifest.json")
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(path)
	if err != nil {
		t.Fatal(err)
	}
	initial, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	first := initial
	first.Generation++

	recoveryErr := errors.New("injected pending durability recovery failure")
	syncCalls := 0
	store.syncDirectory = func(string) error {
		syncCalls++
		if syncCalls <= 2 {
			return recoveryErr
		}
		return nil
	}
	if err := store.CompareAndSwap(ctx, initial.Generation, first); !errors.Is(err, recoveryErr) {
		t.Fatalf("initial CAS error=%v, want directory sync failure", err)
	}
	if !store.pendingDurability {
		t.Fatal("initial directory sync failure did not retain pending durability")
	}

	second := first
	second.Generation++
	if err := store.CompareAndSwap(ctx, first.Generation, second); !errors.Is(err, recoveryErr) {
		t.Fatalf("retry CAS error=%v, want pending durability barrier failure", err)
	}
	if !store.pendingDurability {
		t.Fatal("failed recovery barrier cleared pending durability")
	}
	persisted, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if persisted.Generation != first.Generation {
		t.Fatalf("generation after failed recovery=%d, want %d; next CAS must not persist", persisted.Generation, first.Generation)
	}

	if err := store.CompareAndSwap(ctx, first.Generation, second); err != nil {
		t.Fatalf("CAS after successful durability recovery: %v", err)
	}
	if store.pendingDurability {
		t.Fatal("successful recovery and subsequent commit left pending durability set")
	}
	if syncCalls != 4 {
		t.Fatalf("directory sync calls=%d, want 4 (initial failure, failed recovery, successful recovery, next commit)", syncCalls)
	}
	persisted, err = store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if persisted.Generation != second.Generation {
		t.Fatalf("final generation=%d, want %d", persisted.Generation, second.Generation)
	}
}


func TestRejectDuplicateWALManifestJSONKeysV1RequiresSingleCompleteDocument(t *testing.T) {
	tests := []struct {
		name string
		data string
		wantErr bool
	}{
		{name: "leading and trailing whitespace", data: " \n\t{} \n", wantErr: false},
		{name: "second root value", data: "{} {}", wantErr: true},
		{name: "trailing garbage", data: "{} trailing", wantErr: true},
		{name: "unterminated object", data: "{\"version\":1", wantErr: true},
		{name: "unterminated array", data: "{\"segments\":[}", wantErr: true},
		{name: "nested duplicate after array boundary", data: "{\"segments\":[{\"id\":\"a\",\"id\":\"b\"}]}", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := rejectDuplicateWALManifestJSONKeysV1([]byte(tt.data))
			if (err != nil) != tt.wantErr {
				t.Fatalf("rejectDuplicateWALManifestJSONKeysV1(%q) error=%v, wantErr=%v", tt.data, err, tt.wantErr)
			}
		})
	}
}


func TestRejectDuplicateWALManifestJSONKeysV1RejectsInvalidUTF8(t *testing.T) {
	tests := [][]byte{
		[]byte{'{', '"', 'x', '"', ':', '"', 0xff, '"', '}'},
		[]byte{'{', '"', 'x', 0xc3, 0x28, '"', ':', '1', '}'},
	}
	for i, data := range tests {
		if err := rejectDuplicateWALManifestJSONKeysV1(data); err == nil || !strings.Contains(err.Error(), "valid UTF-8") {
			t.Errorf("fixture %d error=%v, want invalid UTF-8 rejection", i, err)
		}
	}
}



type replacePathOnWALManifestTempSyncV1 struct {
	resourceRecoveryTaskConsumerWALManifestTempFileV1
	name string
	replacement []byte
	closed bool
}

func (f *replacePathOnWALManifestTempSyncV1) Sync() error {
	if err := f.resourceRecoveryTaskConsumerWALManifestTempFileV1.Sync(); err != nil {
		return err
	}
	// Windows does not permit renaming an open file without delete sharing.
	// Close the owned handle before substituting the pathname, then make the
	// wrapper's subsequent Close idempotent so writeAtomic reaches revalidation.
	if err := f.resourceRecoveryTaskConsumerWALManifestTempFileV1.Close(); err != nil {
		return err
	}
	f.closed = true
	// Closing first avoids Windows sharing violations. Remove and recreate
	// the pathname rather than renaming a just-closed temp file; this fixture
	// exercises identity substitution, not rename semantics.
	if err := os.Remove(f.name); err != nil {
		return err
	}
	return os.WriteFile(f.name, f.replacement, 0600)
}

func (f *replacePathOnWALManifestTempSyncV1) Close() error {
	if f.closed {
		return nil
	}
	f.closed = true
	return f.resourceRecoveryTaskConsumerWALManifestTempFileV1.Close()
}

func TestWALManifestWriteAtomicDoesNotPublishOrRemoveReplacedTempAfterSync(t *testing.T) {
	dir := t.TempDir()
	destination := filepath.Join(dir, "manifest.json")
	original := []byte("authoritative manifest remains unchanged")
	if err := os.WriteFile(destination, original, 0600); err != nil { t.Fatal(err) }
	replacement := []byte("replacement owned by another actor")
	store := &FileResourceRecoveryTaskConsumerWALManifestStoreV1{path:destination}
	var tempPath string
	store.createTemp = func(dir, pattern string) (resourceRecoveryTaskConsumerWALManifestTempFileV1, error) {
		file, err := os.CreateTemp(dir, pattern)
		if err != nil { return nil, err }
		tempPath = file.Name()
		return &replacePathOnWALManifestTempSyncV1{resourceRecoveryTaskConsumerWALManifestTempFileV1:file, name:tempPath, replacement:replacement}, nil
	}
	renameCalls := 0
	store.renameFile = func(oldPath, newPath string) error {
		renameCalls++
		return os.Rename(oldPath, newPath)
	}
	store.removeFile = os.Remove
	err := store.writeAtomic(NewResourceRecoveryTaskConsumerWALManifestV1())
	if err == nil || !strings.Contains(err.Error(), "changed identity before publication") {
		t.Fatalf("error=%v, want temp identity refusal", err)
	}
	if renameCalls != 0 { t.Fatalf("rename called %d times after temp replacement", renameCalls) }
	got, readErr := os.ReadFile(tempPath)
	if readErr != nil { t.Fatalf("replacement temp path was removed: %v", readErr) }
	if !bytes.Equal(got, replacement) { t.Fatalf("replacement contents changed: %q", got) }
	after, readErr := os.ReadFile(destination)
	if readErr != nil { t.Fatal(readErr) }
	if !bytes.Equal(after, original) { t.Fatalf("authoritative manifest changed: %q", after) }
}



func TestWALManifestV1LockReleaseClosesBeforeRemovalAndPreservesCloseReplacement(t *testing.T) {
	dir := t.TempDir()
	lockPath := filepath.Join(dir, "manifest.lock")
	ownedPath := lockPath + ".owned"
	if err := os.Mkdir(lockPath, 0700); err != nil { t.Fatal(err) }
	ownedInfo, err := os.Lstat(lockPath)
	if err != nil { t.Fatal(err) }

	closeCalls, removeCalls := 0, 0
	replacement := []byte("replacement lock directory owner")
	got := releaseWALManifestLockV1(lockPath, ownedInfo, func() error {
		closeCalls++
		if err := os.Rename(lockPath, ownedPath); err != nil { return err }
		if err := os.Mkdir(lockPath, 0700); err != nil { return err }
		return os.WriteFile(filepath.Join(lockPath, "owner"), replacement, 0600)
	}, func(path string) error {
		removeCalls++
		return os.Remove(path)
	})
	if got == nil || !strings.Contains(got.Error(), "ownership changed after close") {
		t.Fatalf("error=%v, want post-close ownership refusal", got)
	}
	if closeCalls != 1 { t.Fatalf("close called %d times, want exactly once", closeCalls) }
	if removeCalls != 0 { t.Fatalf("replacement removal called %d times, want 0", removeCalls) }
	data, err := os.ReadFile(filepath.Join(lockPath, "owner"))
	if err != nil { t.Fatalf("replacement lock directory was removed: %v", err) }
	if !bytes.Equal(data, replacement) { t.Fatalf("replacement owner data changed: %q", data) }
	if info, err := os.Stat(ownedPath); err != nil || !info.IsDir() {
		t.Fatalf("original lock directory backup missing: info=%v err=%v", info, err)
	}
}


func TestWALManifestV1LockDirectorySyncFailureCleansAcquiredLock(t *testing.T) {
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(t.TempDir(), "wal.manifest.json"))
	if err != nil { t.Fatal(err) }
	wantErr := errors.New("injected lock directory sync failure")
	store.lockDirectorySync = func(string) error { return wantErr }
	if _, err := store.acquireLock(context.Background()); !errors.Is(err, wantErr) {
		t.Fatalf("acquireLock error=%v, want directory sync failure", err)
	}
	if _, err := os.Lstat(store.path + ".lock"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed durable lock acquisition left lock directory: %v", err)
	}
}

func TestWALManifestV1LockReleaseDirectorySyncFailureIsReported(t *testing.T) {
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(t.TempDir(), "wal.manifest.json"))
	if err != nil { t.Fatal(err) }
	release, err := store.acquireLock(context.Background())
	if err != nil { t.Fatal(err) }
	wantErr := errors.New("injected lock release directory sync failure")
	store.lockDirectorySync = func(string) error { return wantErr }
	if err := release(); !errors.Is(err, wantErr) {
		t.Fatalf("release error=%v, want directory sync failure", err)
	}
	if _, err := os.Lstat(store.path + ".lock"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("lock directory should be removed before failed directory sync: %v", err)
	}
}


type replacingWALManifestReaderV1 struct {
	*os.File
	replace func() error
	replaced bool
}

func (r *replacingWALManifestReaderV1) Read(p []byte) (int, error) {
	return r.File.Read(p)
}

func (r *replacingWALManifestReaderV1) Close() error {
	closeErr := r.File.Close()
	if closeErr != nil {
		return closeErr
	}
	if !r.replaced {
		r.replaced = true
		return r.replace()
	}
	return nil
}

func TestWALManifestLoadRejectsPathReplacementAfterRead(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "manifest.json")
	replacementPath := filepath.Join(dir, "replacement.json")
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(path)
	if err != nil {
		t.Fatal(err)
	}
	replacement := []byte(`{"version":1,"generation":77,"segments":[]}`)
	if err := os.WriteFile(replacementPath, replacement, 0600); err != nil {
		t.Fatal(err)
	}
	store.openManifestFile = func(openPath string) (resourceRecoveryTaskConsumerWALManifestReaderV1, error) {
		file, err := os.Open(openPath)
		if err != nil {
			return nil, err
		}
		return &replacingWALManifestReaderV1{
			File: file,
			replace: func() error {
				if err := os.Remove(openPath); err != nil {
					return err
				}
				return os.Rename(replacementPath, openPath)
			},
		}, nil
	}
	if _, err := store.loadUnlocked(); err == nil || !strings.Contains(err.Error(), "changed identity while reading") {
		t.Fatalf("loadUnlocked error=%v, want post-read path identity rejection", err)
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, replacement) {
		t.Fatalf("replacement manifest was modified: data=%q err=%v", got, err)
	}
}


func TestWALSegmentPathIdentityRejectsReplacementAfterRead(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "segment.wal")
	replacementPath := filepath.Join(dir, "replacement.wal")
	if err := os.WriteFile(path, []byte("opened-segment"), 0600); err != nil {
		t.Fatal(err)
	}
	opened, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(replacementPath, []byte("replacement-segment"), 0600); err != nil {
		t.Fatal(err)
	}
	replacementInfo, err := os.Stat(replacementPath)
	if err != nil {
		t.Fatal(err)
	}
	// Inject the post-read pathname observation instead of relying on the
	// host filesystem's file-ID reuse and rename semantics (which differ on
	// Windows and some compatibility filesystems).
	if err := validateWALSegmentPathIdentityAfterReadWithLstatV1(path, opened, func(string) (os.FileInfo, error) {
		return replacementInfo, nil
	}); err == nil || !strings.Contains(err.Error(), "changed identity while reading") {
		t.Fatalf("path validation error=%v, want replacement rejection", err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "opened-segment" {
		t.Fatalf("identity validation modified the original segment: data=%q err=%v", got, err)
	}
}

func TestWALSealedSegmentFailureCleanupPreservesInstalledPath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "segment.wal")
	replacement := []byte("another actor's installed segment")
	if err := os.WriteFile(path, replacement, 0600); err != nil {
		t.Fatal(err)
	}
	cause := errors.New("injected post-install failure")
	_, gotErr := preserveFailedWALSegmentPathV1(path, cause)
	if !errors.Is(gotErr, cause) || !strings.Contains(gotErr.Error(), "automatic path cleanup is intentionally disabled") {
		t.Fatalf("cleanup error=%v, want cause and explicit preservation diagnostic", gotErr)
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, replacement) {
		t.Fatalf("installed segment was modified: data=%q err=%v", got, err)
	}
}

func TestWALManifestEncodedSizeLimitV1(t *testing.T) {
	limit := int(resourceRecoveryTaskConsumerWALManifestMaxBytesV1)
	if err := validateWALManifestEncodedSizeV1(make([]byte, limit)); err != nil {
		t.Fatalf("payload at exact limit rejected: %v", err)
	}
	if err := validateWALManifestEncodedSizeV1(make([]byte, limit+1)); err == nil {
		t.Fatal("payload above read limit accepted for persistence")
	}
}

func TestWALManifestLoadRejectsTrailingJSONValue(t *testing.T) {
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(t.TempDir(), "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	valid := `{"version":1,"generation":9,"segments":[]}`
	for _, suffix := range []string{
		` {"version":1,"generation":10,"segments":[]}`,
		` true`,
	} {
		t.Run(suffix, func(t *testing.T) {
			if err := os.WriteFile(store.path, []byte(valid+suffix), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := store.loadUnlocked(); err == nil || !strings.Contains(err.Error(), "trailing JSON data") {
				t.Fatalf("loadUnlocked error=%v, want trailing JSON rejection", err)
			}
		})
	}
	if err := os.WriteFile(store.path, []byte(valid+" \n\t"), 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.loadUnlocked()
	if err != nil {
		t.Fatalf("valid manifest with trailing whitespace rejected: %v", err)
	}
	if loaded.Generation != 9 {
		t.Fatalf("loaded generation=%d, want 9", loaded.Generation)
	}
}


func TestWALManifestTempCleanupPreservesReplacementMovedIntoQuarantineV1(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "manifest.tmp")
	if err := os.WriteFile(path, []byte("owned"), 0600); err != nil {
		t.Fatal(err)
	}
	owned, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	replacement := []byte("replacement installed at quarantine path")
	var quarantinedPath string
	renameFile := func(source, destination string) error {
		if err := os.Rename(source, destination); err != nil {
			return err
		}
		quarantinedPath = destination
		if err := os.Remove(destination); err != nil {
			return err
		}
		return os.WriteFile(destination, replacement, 0600)
	}
	err = removeOwnedWALManifestTempFileV1(path, owned, renameFile, os.Remove)
	if err == nil || !strings.Contains(err.Error(), "unexpected file preserved") {
		t.Fatalf("cleanup error=%v, want ownership refusal", err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("original temp path still exists after quarantine move: %v", err)
	}
	data, err := os.ReadFile(quarantinedPath)
	if err != nil {
		t.Fatalf("replacement quarantine entry was removed: %v", err)
	}
	if !bytes.Equal(data, replacement) {
		t.Fatalf("replacement quarantine entry changed: %q", data)
	}
}
