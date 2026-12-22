package runtime

import (
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWALRetentionEarlyLockReleaseErrorsAreJoined(t *testing.T) {
	primaryErr := errors.New("injected retention refusal")
	readerReleaseErr := errors.New("injected reader-gate release failure")
	fenceReleaseErr := errors.New("injected retention-fence release failure")

	tests := []struct {
		name string
		readerRelease bool
		fenceRelease bool
	}{
		{name: "reader gate acquisition failed", fenceRelease: true},
		{name: "reader count failed", readerRelease: true, fenceRelease: true},
		{name: "active readers refused", readerRelease: true, fenceRelease: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var readerCalls, fenceCalls int
			var readerRelease func() error
			if tt.readerRelease {
				readerRelease = func() error {
					readerCalls++
					return readerReleaseErr
				}
			}
			var fenceRelease func() error
			if tt.fenceRelease {
				fenceRelease = func() error {
					fenceCalls++
					return fenceReleaseErr
				}
			}
			err := joinWALRetentionEarlyLockReleaseErrorsV1(primaryErr, readerRelease, fenceRelease, tt.name)
			if !errors.Is(err, primaryErr) {
				t.Fatalf("joined error lost primary cause: %v", err)
			}
			if tt.readerRelease && !errors.Is(err, readerReleaseErr) {
				t.Fatalf("joined error lost reader-gate release failure: %v", err)
			}
			if tt.fenceRelease && !errors.Is(err, fenceReleaseErr) {
				t.Fatalf("joined error lost retention-fence release failure: %v", err)
			}
			wantReaderCalls, wantFenceCalls := 0, 0
			if tt.readerRelease { wantReaderCalls = 1 }
			if tt.fenceRelease { wantFenceCalls = 1 }
			if readerCalls != wantReaderCalls || fenceCalls != wantFenceCalls {
				t.Fatalf("release calls reader=%d fence=%d, want reader=%d fence=%d", readerCalls, fenceCalls, wantReaderCalls, wantFenceCalls)
			}
		})
	}
}

func TestWALRetentionExecutorV1RejectsMissingConfiguration(t *testing.T) {
	ctx := context.Background()
	if err := RunFileResourceRecoveryTaskConsumerWALRetentionV1(ctx, t.TempDir(), "stream", nil, nil); err == nil {
		t.Fatal("executor accepted missing dependencies")
	}
	if err := RunFileResourceRecoveryTaskConsumerWALRetentionV1(nil, t.TempDir(), "stream", nil, nil); err == nil {
		t.Fatal("executor accepted nil context")
	}
}

func TestWALRetentionExecutorV1RejectsPreparedIntentWithoutManifestPublication(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir,"manifest.json"))
	if err != nil { t.Fatal(err) }
	intent := validWALRetentionIntentForTestV1()
	if err := SaveFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx,dir,intent); err != nil { t.Fatal(err) }
	err = RunFileResourceRecoveryTaskConsumerWALRetentionV1(ctx,dir,intent.StreamID,store,nil)
	if err == nil { t.Fatal("executor silently overwrote unfinished Prepared intent") }
	got, loadErr := LoadFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx,dir)
	if loadErr != nil { t.Fatal(loadErr) }
	if got.RetentionID != intent.RetentionID || got.Phase != ResourceRecoveryTaskConsumerWALRetentionPreparedV1 {
		t.Fatalf("Prepared intent mutated during refusal: %+v",got)
	}
	if _, statErr := os.Stat(filepath.Join(dir,".wal-retention.lock")); !errors.Is(statErr,os.ErrNotExist) {
		t.Fatalf("retention fence leaked: %v",statErr)
	}
}

func TestWALRetentionExecutorV1RejectsActiveReaderLease(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "manifest.json"))
	if err != nil { t.Fatal(err) }
	lease, err := AcquireFileResourceRecoveryTaskConsumerWALReaderLeaseV1(dir)
	if err != nil { t.Fatal(err) }
	defer lease.Release()

	err = RunFileResourceRecoveryTaskConsumerWALRetentionV1(ctx, dir, "stream", store, &ResourceRecoveryTaskConsumerWALRecoveryV1{})
	if !errors.Is(err, ErrResourceRecoveryTaskConsumerWALActiveReadersV1) {
		t.Fatalf("retention with active reader lease returned %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, ".wal-retention.lock")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("retention fence leaked after refusing active reader: %v", statErr)
	}
}

func TestWALRetentionExecutorV1CommittedIntentRetirementRetriesDirectorySync(t *testing.T) {
	dir := t.TempDir()
	intent := validWALRetentionIntentForTestV1()
	// Persist legal phase history without exercising directory fsync here;
	// the behavior under test is the retirement sync and its retry.
	persistPhase := func(value ResourceRecoveryTaskConsumerWALRetentionIntentV1) error {
		return saveFileResourceRecoveryTaskConsumerWALRetentionIntentV1(
			context.Background(), dir, value, func(string) error { return nil },
		)
	}
	if err := persistPhase(intent); err != nil {
		t.Fatal(err)
	}
	intent.Phase = ResourceRecoveryTaskConsumerWALRetentionManifestPublishedV1
	intent.UpdatedAt = intent.UpdatedAt.Add(time.Second)
	if err := persistPhase(intent); err != nil {
		t.Fatalf("advance retention intent to ManifestPublished: %v", err)
	}
	intent.Phase = ResourceRecoveryTaskConsumerWALRetentionFilesRemovedV1
	intent.UpdatedAt = intent.UpdatedAt.Add(time.Second)
	if err := SaveFileResourceRecoveryTaskConsumerWALRetentionIntentV1(context.Background(), dir, intent); err != nil {
		t.Fatalf("advance retention intent to FilesRemoved: %v", err)
	}
	intent.Phase = ResourceRecoveryTaskConsumerWALRetentionCommittedV1
	intent.UpdatedAt = intent.UpdatedAt.Add(time.Second)
	if err := SaveFileResourceRecoveryTaskConsumerWALRetentionIntentV1(context.Background(), dir, intent); err != nil {
		t.Fatalf("advance retention intent to Committed: %v", err)
	}
	intentPath := filepath.Join(dir, ".wal-retention.intent.json")
	syncErr := errors.New("injected retirement directory sync failure")
	calls := 0
	err := retireCommittedWALRetentionIntentV1(dir, func(string) error {
		calls++
		return syncErr
	})
	if !errors.Is(err, syncErr) {
		t.Fatalf("retirement did not propagate directory sync failure: %v", err)
	}
	if _, statErr := os.Stat(intentPath); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("committed intent should already be unlinked: %v", statErr)
	}

	err = retireCommittedWALRetentionIntentV1(dir, func(string) error {
		calls++
		return nil
	})
	if err != nil {
		t.Fatalf("retry after successful unlink did not complete directory sync: %v", err)
	}
	if calls != 2 {
		t.Fatalf("directory sync called %d times, want 2", calls)
	}
}

func TestWALRetentionPreparedPublicationEvidenceV1ChecksCheckpointBoundary(t *testing.T) {
	intent := validWALRetentionIntentForTestV1()
	now := time.Now().UTC()
	remaining := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "remaining", FileName: "remaining.wal", FirstSequence: 7, LastSequence: 8,
		FrameCount: 2, ByteSize: 64, SHA256: [32]byte{7}, SealedAt: now,
	}
	valid := ResourceRecoveryTaskConsumerWALManifestV1{
		Version: resourceRecoveryTaskConsumerWALManifestVersionV1,
		Generation: intent.TargetManifestGeneration,
		Segments: []ResourceRecoveryTaskConsumerWALSegmentV1{remaining},
		ActiveSegmentID: "active", ActiveFileName: "active.wal", ActiveFirstSequence: 9,
	}
	if err := validatePreparedWALRetentionPublicationV1(valid, intent); err != nil {
		t.Fatalf("valid target publication rejected: %v", err)
	}

	tests := []struct {
		name string
		mutate func(*ResourceRecoveryTaskConsumerWALManifestV1)
	}{
		{"selected segment still referenced", func(m *ResourceRecoveryTaskConsumerWALManifestV1) {
			m.Segments = append([]ResourceRecoveryTaskConsumerWALSegmentV1{intent.Segments[0]}, m.Segments...)
		}},
		{"checkpoint-covered segment remains", func(m *ResourceRecoveryTaskConsumerWALManifestV1) {
			covered := remaining
			covered.ID, covered.FileName = "covered", "covered.wal"
			covered.FirstSequence, covered.LastSequence, covered.FrameCount = 5, 6, 2
			m.Segments = []ResourceRecoveryTaskConsumerWALSegmentV1{covered}
			m.ActiveFirstSequence = 7
		}},
		{"active segment overlaps checkpoint", func(m *ResourceRecoveryTaskConsumerWALManifestV1) {
			m.Segments = []ResourceRecoveryTaskConsumerWALSegmentV1{}
			m.ActiveFirstSequence = intent.CheckpointThroughSequence
		}},
		{"wrong generation", func(m *ResourceRecoveryTaskConsumerWALManifestV1) {
			m.Generation++
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			candidate := valid
			candidate.Segments = append([]ResourceRecoveryTaskConsumerWALSegmentV1(nil), valid.Segments...)
			tt.mutate(&candidate)
			if err := validatePreparedWALRetentionPublicationV1(candidate, intent); err == nil {
				t.Fatal("invalid publication evidence was accepted")
			}
		})
	}
}

 
func TestWALRetentionPreparedPublicationEvidenceV1RequiresExactTargetDigest(t *testing.T) {
	intent := validWALRetentionIntentForTestV1()
	now := time.Now().UTC()
	remaining := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "remaining-digest", FileName: "remaining-digest.wal", FirstSequence: 7, LastSequence: 8,
		FrameCount: 2, ByteSize: 64, SHA256: [32]byte{7}, SealedAt: now,
	}
	manifest := ResourceRecoveryTaskConsumerWALManifestV1{
		Version: resourceRecoveryTaskConsumerWALManifestVersionV1,
		Generation: intent.TargetManifestGeneration,
		Segments: []ResourceRecoveryTaskConsumerWALSegmentV1{remaining},
		ActiveSegmentID: "active-digest", ActiveFileName: "active-digest.wal", ActiveFirstSequence: 9,
	}
	digest, err := WALManifestDigestV1(manifest)
	if err != nil { t.Fatal(err) }
	intent.SourceManifestHash = [32]byte{1}
	intent.TargetManifestHash = digest
	if err := validatePreparedWALRetentionPublicationV1(manifest, intent); err != nil {
		t.Fatalf("matching target digest rejected: %v", err)
	}
	intent.TargetManifestHash[0] ^= 0xff
	if err := validatePreparedWALRetentionPublicationV1(manifest, intent); err == nil {
		t.Fatal("recovery accepted target Manifest with mismatched digest")
	}
}

func TestWALManifestDigestV1IsDeterministicAndContentSensitive(t *testing.T) {
	manifest, _ := retentionManifestForTransitionTestV1()
	first, err := WALManifestDigestV1(manifest)
	if err != nil { t.Fatal(err) }
	second, err := WALManifestDigestV1(manifest)
	if err != nil { t.Fatal(err) }
	if first != second { t.Fatal("identical manifests produced different digests") }
	manifest.ActiveSegmentID = "active-4-changed"
	changed, err := WALManifestDigestV1(manifest)
	if err != nil { t.Fatal(err) }
	if changed == first { t.Fatal("manifest digest ignored a content change") }
}


func TestWALRetentionExecutorV1RunsTwoAnchoredFileBackedRoundsAcrossRestarts(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, "manifest.json")
	coordinationPath := filepath.Join(dir, "coordination.json")

	// Start with a durable coordination snapshot and a live ownership token.
	memory, token := newV2OwnershipFixture(t)
	initial, err := memory.Load(ctx)
	if err != nil { t.Fatal(err) }
	fileCoordination, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(coordinationPath)
	if err != nil { t.Fatal(err) }
	if err := fileCoordination.CompareAndSwap(ctx, 0, initial); err != nil { t.Fatal(err) }
	ownership, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(fileCoordination)
	if err != nil { t.Fatal(err) }
	if err := ownership.ActivateOwnership(ctx, token); err != nil { t.Fatal(err) }
	committer, err := NewResourceRecoveryTaskConsumerWALCommitterV1(&testWALAppenderV1{}, ownership)
	if err != nil { t.Fatal(err) }
	recovery := &ResourceRecoveryTaskConsumerWALRecoveryV1{
		Committer: committer,
		Resolver: func(frame ResourceRecoveryTaskConsumerWALFrameV1) (ResourceRecoveryTaskConsumerWALReplayTargetV1, error) {
			return ResourceRecoveryTaskConsumerWALReplayTargetV1{
				Token: token, EffectID: "file-round-" + string(rune('0'+frame.Sequence)),
			}, nil
		},
	}

	// Round one: checkpoint a complete two-frame prefix, then persist it as
	// two independently verifiable sealed files and an empty active segment.
	firstFrames := []ResourceRecoveryTaskConsumerWALFrameV1{
		{Sequence: 1, Payload: []byte("round-one-a")},
		{Sequence: 2, Payload: []byte("round-one-b")},
	}
	firstWAL := encodeWALRecoveryFramesForTest(t, firstFrames...)
	if _, err := recovery.RecoverAndCheckpoint(ctx, "file-retention-stream", firstWAL); err != nil {
		t.Fatalf("first-round checkpoint: %v", err)
	}
	firstSegments := make([]ResourceRecoveryTaskConsumerWALSegmentV1, 0, len(firstFrames))
	for i, frame := range firstFrames {
		data := encodeWALRecoveryFramesForTest(t, frame)
		name := "round-one-" + string(rune('a'+i)) + ".wal"
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil { t.Fatal(err) }
		firstSegments = append(firstSegments, ResourceRecoveryTaskConsumerWALSegmentV1{
			ID: "round-one-" + string(rune('a'+i)), FileName: name,
			FirstSequence: frame.Sequence, LastSequence: frame.Sequence, FrameCount: 1,
			ByteSize: uint64(len(data)), SHA256: sha256.Sum256(data), SealedAt: time.Now().UTC(),
		})
	}
	if err := CreateActiveResourceRecoveryTaskConsumerWALSegmentV1(dir, "active-round-two", "active-round-two.wal"); err != nil {
		t.Fatal(err)
	}
	manifestStore, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(manifestPath)
	if err != nil { t.Fatal(err) }
	firstManifest := ResourceRecoveryTaskConsumerWALManifestV1{
		Version: resourceRecoveryTaskConsumerWALManifestVersionV1, Generation: 1,
		Segments: firstSegments, ActiveSegmentID: "active-round-two",
		ActiveFileName: "active-round-two.wal", ActiveFirstSequence: 3,
	}
	if err := manifestStore.persist(firstManifest); err != nil { t.Fatal(err) }
	if err := RunFileResourceRecoveryTaskConsumerWALRetentionV1(ctx, dir, "file-retention-stream", manifestStore, recovery); err != nil {
		t.Fatalf("first retention round: %v", err)
	}
	firstAnchor, err := LoadFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(ctx, dir)
	if err != nil { t.Fatalf("load first anchor: %v", err) }
	if firstAnchor.ThroughSequence != 2 || firstAnchor.ManifestGeneration != 2 {
		t.Fatalf("first anchor=%+v", firstAnchor)
	}
	for _, segment := range firstSegments {
		if _, err := os.Stat(filepath.Join(dir, segment.FileName)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("first-round WAL segment %q was not removed: %v", segment.ID, err)
		}
	}

	// Simulate process restart: reopen both durable stores and rebuild the
	// recovery/ownership adapters rather than reusing their in-memory objects.
	manifestStore, err = OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(manifestPath)
	if err != nil { t.Fatal(err) }
	fileCoordination, err = NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(coordinationPath)
	if err != nil { t.Fatal(err) }
	ownership, err = NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(fileCoordination)
	if err != nil { t.Fatal(err) }
	committer, err = NewResourceRecoveryTaskConsumerWALCommitterV1(&testWALAppenderV1{}, ownership)
	if err != nil { t.Fatal(err) }
	recovery = &ResourceRecoveryTaskConsumerWALRecoveryV1{
		Committer: committer,
		Resolver: func(frame ResourceRecoveryTaskConsumerWALFrameV1) (ResourceRecoveryTaskConsumerWALReplayTargetV1, error) {
			return ResourceRecoveryTaskConsumerWALReplayTargetV1{
				Token: token, EffectID: "file-round-" + string(rune('0'+frame.Sequence)),
			}, nil
		},
	}

	// Retire the prior committed intent and append a second suffix to the
	// previously active file. Rotate that file into one sealed segment.
	secondFrames := []ResourceRecoveryTaskConsumerWALFrameV1{
		{Sequence: 3, Payload: []byte("round-two-a")},
		{Sequence: 4, Payload: []byte("round-two-b")},
	}
	secondWAL := encodeWALRecoveryFramesForTest(t, secondFrames...)
	if err := os.WriteFile(filepath.Join(dir, "active-round-two.wal"), secondWAL, 0600); err != nil { t.Fatal(err) }
	secondSegment := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "round-two", FileName: "round-two.wal", FirstSequence: 3, LastSequence: 4,
		FrameCount: 2, ByteSize: uint64(len(secondWAL)), SHA256: sha256.Sum256(secondWAL),
		SealedAt: time.Now().UTC(),
	}
	if err := os.Rename(filepath.Join(dir, "active-round-two.wal"), filepath.Join(dir, secondSegment.FileName)); err != nil {
		t.Fatalf("rotate active WAL into sealed segment: %v", err)
	}
	if err := CreateActiveResourceRecoveryTaskConsumerWALSegmentV1(dir, "active-round-three", "active-round-three.wal"); err != nil {
		t.Fatal(err)
	}
	current, err := manifestStore.Load(ctx)
	if err != nil { t.Fatal(err) }
	rotated := current
	rotated.Generation++
	rotated.Segments = []ResourceRecoveryTaskConsumerWALSegmentV1{secondSegment}
	rotated.ActiveSegmentID = "active-round-three"
	rotated.ActiveFileName = "active-round-three.wal"
	rotated.ActiveFirstSequence = 5
	if err := manifestStore.persist(rotated); err != nil { t.Fatal(err) }

	// Commit the suffix effects and an anchored checkpoint whose base is the
	// persisted first-round Anchor. No bytes from the deleted prefix are used.
	for _, frame := range secondFrames {
		if err := ownership.CommitWALFenced(ctx, token, frame.Sequence,
			"file-round-"+string(rune('0'+frame.Sequence)), frame.Payload); err != nil {
			t.Fatalf("commit suffix sequence %d: %v", frame.Sequence, err)
		}
	}
	through, count, suffixDigest, err := BuildResourceRecoveryTaskConsumerWALCheckpointChainDigestV1(
		firstAnchor.ThroughSequence, firstAnchor.AnchorHash, secondWAL,
	)
	if err != nil { t.Fatal(err) }
	if through != 4 || count != 2 { t.Fatalf("second suffix through/count=%d/%d", through, count) }
	snapshot, err := fileCoordination.Load(ctx)
	if err != nil { t.Fatal(err) }
	anchoredCheckpoint, err := NewResourceRecoveryTaskConsumerWALCheckpointAnchoredV1(
		"file-retention-stream", through, firstAnchor.ThroughSequence,
		firstAnchor.AnchorHash, suffixDigest, snapshot.Revision+1, time.Now().UTC(),
	)
	if err != nil { t.Fatal(err) }
	chainStore, err := NewResourceRecoveryTaskConsumerWALCheckpointChainStoreV1(fileCoordination)
	if err != nil { t.Fatal(err) }
	if err := chainStore.CommitAnchored(ctx, snapshot.Revision, anchoredCheckpoint, firstAnchor); err != nil {
		t.Fatalf("commit second-round anchored checkpoint: %v", err)
	}

	// This call first retires the previous Committed intent, then proves and
	// removes the second round using the persisted Anchor plus suffix only.
	if err := RunFileResourceRecoveryTaskConsumerWALRetentionV1(ctx, dir, "file-retention-stream", manifestStore, recovery); err != nil {
		t.Fatalf("second retention round: %v", err)
	}
	secondAnchor, err := LoadFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(ctx, dir)
	if err != nil { t.Fatalf("load second anchor: %v", err) }
	if secondAnchor.ThroughSequence != 4 || secondAnchor.ManifestGeneration != 4 ||
		secondAnchor.PreviousAnchorHash != firstAnchor.AnchorHash {
		t.Fatalf("second anchor does not extend first anchor: first=%+v second=%+v", firstAnchor, secondAnchor)
	}
	if _, err := os.Stat(filepath.Join(dir, secondSegment.FileName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("second-round WAL segment was not removed: %v", err)
	}

	// Restart once more and verify the durable chain/checkpoint and suffix-only
	// proof after both old WAL generations have physically disappeared.
	manifestStore, err = OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(manifestPath)
	if err != nil { t.Fatal(err) }
	fileCoordination, err = NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(coordinationPath)
	if err != nil { t.Fatal(err) }
	ownership, err = NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(fileCoordination)
	if err != nil { t.Fatal(err) }
	committer, err = NewResourceRecoveryTaskConsumerWALCommitterV1(&testWALAppenderV1{}, ownership)
	if err != nil { t.Fatal(err) }
	recovery = &ResourceRecoveryTaskConsumerWALRecoveryV1{
		Committer: committer,
		Resolver: func(frame ResourceRecoveryTaskConsumerWALFrameV1) (ResourceRecoveryTaskConsumerWALReplayTargetV1, error) {
			return ResourceRecoveryTaskConsumerWALReplayTargetV1{
				Token: token, EffectID: "file-round-" + string(rune('0'+frame.Sequence)),
			}, nil
		},
	}
	finalManifest, err := manifestStore.Load(ctx)
	if err != nil { t.Fatal(err) }
	if finalManifest.Generation != 4 || len(finalManifest.Segments) != 0 ||
		finalManifest.ActiveFirstSequence != 5 {
		t.Fatalf("unexpected final manifest after restart: %+v", finalManifest)
	}
	finalAnchor, err := LoadFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if finalAnchor != secondAnchor { t.Fatalf("reopened anchor differs: got=%+v want=%+v", finalAnchor, secondAnchor) }
	finalProof, err := recovery.BuildRetentionProofFromAnchor(ctx, "file-retention-stream", secondWAL, firstAnchor)
	if err != nil { t.Fatalf("suffix-only proof after restart: %v", err) }
	if finalProof.ThroughSequence != 4 || finalProof.VerifiedFrames != 2 {
		t.Fatalf("unexpected final suffix proof: %+v", finalProof)
	}
	finalChainStore, err := NewResourceRecoveryTaskConsumerWALCheckpointChainStoreV1(fileCoordination)
	if err != nil { t.Fatal(err) }
	finalCheckpoint, ok, err := finalChainStore.Load(ctx, "file-retention-stream")
	if err != nil || !ok { t.Fatalf("reopened checkpoint chain missing: ok=%v err=%v", ok, err) }
	if finalCheckpoint.ThroughSequence != 4 || finalCheckpoint.ChainDigest != finalProof.WALPrefixHash ||
		finalCheckpoint.BaseSequence != firstAnchor.ThroughSequence ||
		finalCheckpoint.BaseAnchorHash != firstAnchor.AnchorHash {
		t.Fatalf("reopened checkpoint=%+v proof=%+v", finalCheckpoint, finalProof)
	}
}


func TestWALRetentionExecutorV1RecoversPreparedIntentAfterManifestPublicationAndRestart(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, "manifest.json")
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(manifestPath)
	if err != nil { t.Fatal(err) }

	intent := validWALRetentionIntentForTestV1()
	intent.RetentionID = "prepared-published-restart"
	intent.SourceManifestHash = [32]byte{0x91}
	for i := range intent.Segments {
		frames := make([]ResourceRecoveryTaskConsumerWALFrameV1, 0, 2)
		for sequence := intent.Segments[i].FirstSequence; sequence <= intent.Segments[i].LastSequence; sequence++ {
			frames = append(frames, ResourceRecoveryTaskConsumerWALFrameV1{
				Sequence: sequence, Payload: []byte("prepared-recovery"),
			})
		}
		data := encodeWALRecoveryFramesForTest(t, frames...)
		if err := os.WriteFile(filepath.Join(dir, intent.Segments[i].FileName), data, 0600); err != nil {
			t.Fatal(err)
		}
		intent.Segments[i].FrameCount = uint64(len(frames))
		intent.Segments[i].ByteSize = uint64(len(data))
		intent.Segments[i].SHA256 = sha256.Sum256(data)
	}

	now := intent.CreatedAt
	remainingData := encodeWALRecoveryFramesForTest(t,
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 7, Payload: []byte("remaining-a")},
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 8, Payload: []byte("remaining-b")},
	)
	remaining := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "prepared-remaining", FileName: "prepared-remaining.wal",
		FirstSequence: 7, LastSequence: 8, FrameCount: 2,
		ByteSize: uint64(len(remainingData)), SHA256: sha256.Sum256(remainingData), SealedAt: now,
	}
	target := ResourceRecoveryTaskConsumerWALManifestV1{
		Version: resourceRecoveryTaskConsumerWALManifestVersionV1,
		Generation: intent.TargetManifestGeneration,
		Segments: []ResourceRecoveryTaskConsumerWALSegmentV1{remaining},
		ActiveSegmentID: "prepared-active", ActiveFileName: "prepared-active.wal",
		ActiveFirstSequence: 9,
	}
	if err := store.persist(target); err != nil { t.Fatal(err) }
	targetHash, err := WALManifestDigestV1(target)
	if err != nil { t.Fatal(err) }
	intent.TargetManifestHash = targetHash
	if err := SaveFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir, intent); err != nil {
		t.Fatal(err)
	}

	// Reopen the Manifest store to model a process restart after the Manifest
	// CAS succeeded but before the Prepared intent advanced to ManifestPublished.
	store, err = OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(manifestPath)
	if err != nil { t.Fatal(err) }
	if err := RunFileResourceRecoveryTaskConsumerWALRetentionV1(
		ctx, dir, intent.StreamID, store, &ResourceRecoveryTaskConsumerWALRecoveryV1{},
	); err != nil {
		t.Fatalf("executor failed to reconcile published Manifest after restart: %v", err)
	}

	got, err := LoadFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if got.Phase != ResourceRecoveryTaskConsumerWALRetentionCommittedV1 {
		t.Fatalf("recovered intent phase=%q, want committed", got.Phase)
	}
	for _, segment := range intent.Segments {
		if _, err := os.Stat(filepath.Join(dir, segment.FileName)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("published prefix segment %q was not finalized: %v", segment.ID, err)
		}
	}
}

func TestWALRetentionExecutorV1RejectsActiveWriterAndReleasesLifecycleLocks(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "manifest.json"))
	if err != nil { t.Fatal(err) }

	sealedData := encodeWALRecoveryFramesForTest(t, ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 1, Payload: []byte("sealed")})
	sealed, err := WriteSealedResourceRecoveryTaskConsumerWALSegmentV1(dir, "sealed-1", "sealed-1.wal", sealedData)
	if err != nil { t.Fatal(err) }
	activePath := filepath.Join(dir, "active-2.wal")
	active, err := OpenFileResourceRecoveryTaskConsumerWALAtSequenceV1(activePath, 1)
	if err != nil { t.Fatal(err) }
	defer active.Close()
	manifest := ResourceRecoveryTaskConsumerWALManifestV1{
		Version: resourceRecoveryTaskConsumerWALManifestVersionV1,
		Generation: 1,
		Segments: []ResourceRecoveryTaskConsumerWALSegmentV1{sealed},
		ActiveSegmentID: "active-2",
		ActiveFileName: "active-2.wal",
		ActiveFirstSequence: 2,
	}
	if err := store.persist(manifest); err != nil { t.Fatal(err) }

	err = RunFileResourceRecoveryTaskConsumerWALRetentionV1(ctx, dir, "writer-fence-stream", store, &ResourceRecoveryTaskConsumerWALRecoveryV1{})
	if err == nil { t.Fatal("retention proceeded while the active WAL writer lock was held") }
	if !strings.Contains(err.Error(), "fence active WAL writer for retention proof") {
		t.Fatalf("retention returned unexpected active-writer error: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, ".wal-retention.lock")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("retention fence leaked after active-writer refusal: %v", statErr)
	}
	if _, statErr := os.Stat(filepath.Join(dir, ".wal-retention.readers.gate.lock")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("reader gate leaked after active-writer refusal: %v", statErr)
	}
	if _, statErr := os.Stat(activePath + ".lock"); statErr != nil {
		t.Fatalf("retention disturbed the active writer lock: %v", statErr)
	}
}
