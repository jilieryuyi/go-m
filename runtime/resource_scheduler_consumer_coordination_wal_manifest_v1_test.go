package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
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
	next.ActiveFirstSequence = 2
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

func TestWALManifestV1RejectsSymlinkSegment(t *testing.T) {
	if os.PathSeparator == '\\\\' { t.Skip("symlink behavior is platform-dependent") }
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
