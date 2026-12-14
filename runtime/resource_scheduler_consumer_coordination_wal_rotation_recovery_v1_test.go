package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"crypto/sha256"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func prepareInterruptedWALRotationV1(t *testing.T, phase ResourceRecoveryTaskConsumerWALRotationPhaseV1, createReplacement bool) (context.Context, string, *FileResourceRecoveryTaskConsumerWALManifestStoreV1, ResourceRecoveryTaskConsumerWALRotationIntentV1) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "wal.manifest.json"))
	if err != nil { t.Fatal(err) }
	data := encodeWALRecoveryFramesForTest(t,
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 21, Payload: []byte("twenty-one")},
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 22, Payload: []byte("twenty-two")},
	)
	if err := os.WriteFile(filepath.Join(dir, "active-21.wal"), data, 0600); err != nil { t.Fatal(err) }
	manifest, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	manifest.Generation++
	manifest.ActiveSegmentID = "active-21"
	manifest.ActiveFileName = "active-21.wal"
	manifest.ActiveFirstSequence = 21
	if err := store.CompareAndSwap(ctx, 0, manifest); err != nil { t.Fatal(err) }
	sealed := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "active-21", FileName: "active-21.wal", FirstSequence: 21, LastSequence: 22,
		FrameCount: 2, ByteSize: uint64(len(data)), SHA256: sha256.Sum256(data), SealedAt: time.Now().UTC(),
	}
	token, err := newWALActiveCreationTokenV1()
	if err != nil { t.Fatal(err) }
	now := time.Now().UTC()
	intent := ResourceRecoveryTaskConsumerWALRotationIntentV1{
		Version: resourceRecoveryTaskConsumerWALRotationIntentVersionV1,
		RotationID: "rotation-recovery-21",
		SourceGeneration: manifest.Generation, TargetGeneration: manifest.Generation+1,
		Sealed: sealed, NextActiveSegmentID: "active-23", NextActiveFileName: "active-23.wal",
		ActiveCreationToken: token,
		CreatedAt: now, UpdatedAt: now,
	}
	// Prepared must be the first durable phase and phases may only advance one
	// durable stage at a time, so an interrupted rotation is reproduced by
	// replaying the protocol up to the phase under test.
	for _, next := range []ResourceRecoveryTaskConsumerWALRotationPhaseV1{
		ResourceRecoveryTaskConsumerWALRotationPreparedV1,
		ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1,
		ResourceRecoveryTaskConsumerWALRotationCommittedV1,
	} {
		intent.Phase = next
		intent.UpdatedAt = now.Add(time.Duration(walRotationIntentPhaseRankV1(next)) * time.Second)
		if err := SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, intent); err != nil { t.Fatal(err) }
		if next == phase { break }
	}
	if createReplacement {
		if err := CreateActiveResourceRecoveryTaskConsumerWALSegmentV1(dir, intent.NextActiveSegmentID, intent.NextActiveFileName); err != nil { t.Fatal(err) }
		if err := persistWALActiveCreationOwnerV1(dir, intent.NextActiveFileName, intent.ActiveCreationToken); err != nil { t.Fatal(err) }
	}
	return ctx, dir, store, intent
}

func TestRecoverFileWALRotationV1CompletesPreparedIntent(t *testing.T) {
	ctx, dir, store, intent := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationPreparedV1, false)
	manifest, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, store, dir)
	if err != nil { t.Fatal(err) }
	if manifest.Generation != intent.TargetGeneration || manifest.ActiveSegmentID != intent.NextActiveSegmentID ||
		manifest.ActiveFirstSequence != 23 || len(manifest.Segments) != 1 {
		t.Fatalf("unexpected recovered manifest: %+v", manifest)
	}
	loaded, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if loaded.Phase != ResourceRecoveryTaskConsumerWALRotationCommittedV1 { t.Fatalf("intent not committed: %s", loaded.Phase) }
	if err := VerifyResourceRecoveryTaskConsumerWALSegmentV1(dir, intent.Sealed); err != nil { t.Fatal(err) }
}

func TestRecoverFileWALRotationV1CompletesActiveCreatedIntent(t *testing.T) {
	ctx, dir, store, intent := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1, true)
	manifest, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, store, dir)
	if err != nil { t.Fatal(err) }
	if manifest.Generation != intent.TargetGeneration || manifest.ActiveFileName != intent.NextActiveFileName {
		t.Fatalf("unexpected recovered manifest: %+v", manifest)
	}
}

func TestRecoverFileWALRotationV1RefusesAmbiguousPreparedReplacement(t *testing.T) {
	ctx, dir, store, _ := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationPreparedV1, true)
	if _, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, store, dir); err == nil {
		t.Fatal("recovery adopted a replacement file whose ownership was ambiguous")
	}
	manifest, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if manifest.Generation != 1 || manifest.ActiveSegmentID != "active-21" {
		t.Fatalf("ambiguous recovery changed authoritative manifest: %+v", manifest)
	}
}

func TestRecoverFileWALRotationV1FinalizesIntentAfterManifestCAS(t *testing.T) {
	ctx, dir, store, intent := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1, true)
	manifest, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	next := manifest
	next.Generation = intent.TargetGeneration
	next.Segments = append(next.Segments, intent.Sealed)
	next.ActiveSegmentID = intent.NextActiveSegmentID
	next.ActiveFileName = intent.NextActiveFileName
	next.ActiveFirstSequence = intent.Sealed.LastSequence+1
	if err := store.CompareAndSwap(ctx, manifest.Generation, next); err != nil { t.Fatal(err) }

	got, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, store, dir)
	if err != nil { t.Fatal(err) }
	if got.Generation != intent.TargetGeneration { t.Fatalf("unexpected manifest: %+v", got) }
	loaded, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if loaded.Phase != ResourceRecoveryTaskConsumerWALRotationCommittedV1 {
		t.Fatalf("intent phase was not finalized after CAS: %s", loaded.Phase)
	}
}


func TestRecoverFileWALRotationV1IsIdempotent(t *testing.T) {
	ctx, dir, store, intent := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationPreparedV1, false)
	first, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, store, dir)
	if err != nil { t.Fatal(err) }
	second, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, store, dir)
	if err != nil { t.Fatal(err) }
	if !EqualWALManifestBytes(first, second) || second.Generation != intent.TargetGeneration {
		t.Fatalf("repeated recovery changed manifest: first=%+v second=%+v", first, second)
	}
}

func TestRecoverFileWALRotationV1DoesNotStealRotationLock(t *testing.T) {
	ctx, dir, store, _ := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationPreparedV1, false)
	lockPath := filepath.Join(dir, ".wal-rotation.lock")
	if err := os.WriteFile(lockPath, []byte("possibly-live-owner"), 0600); err != nil { t.Fatal(err) }
	if _, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, store, dir); err == nil {
		t.Fatal("recovery stole an existing rotation lock")
	}
	if _, err := os.Stat(lockPath); err != nil { t.Fatalf("recovery removed pre-existing lock: %v", err) }
}


// rewriteWALRotationIntentV1 replaces the durable intent with a mutated copy,
// replaying the protocol from Prepared so phase ordering stays legal.
func rewriteWALRotationIntentV1(t *testing.T, ctx context.Context, dir string, intent ResourceRecoveryTaskConsumerWALRotationIntentV1) {
	t.Helper()
	if err := os.Remove(filepath.Join(dir, ".wal-rotation.intent.json")); err != nil { t.Fatal(err) }
	target := intent.Phase
	created := intent.CreatedAt
	for _, next := range []ResourceRecoveryTaskConsumerWALRotationPhaseV1{
		ResourceRecoveryTaskConsumerWALRotationPreparedV1,
		ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1,
		ResourceRecoveryTaskConsumerWALRotationCommittedV1,
	} {
		intent.Phase = next
		intent.UpdatedAt = created.Add(time.Duration(walRotationIntentPhaseRankV1(next)) * time.Second)
		if err := SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, intent); err != nil { t.Fatal(err) }
		if next == target { return }
	}
	t.Fatalf("cannot replay WAL rotation intent to unknown phase %q", target)
}

func commitWALRotationIntentForRetirementTest(t *testing.T, ctx context.Context, dir string, store *FileResourceRecoveryTaskConsumerWALManifestStoreV1, intent ResourceRecoveryTaskConsumerWALRotationIntentV1) {
	t.Helper()
	manifest, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	next := manifest
	next.Generation = intent.TargetGeneration
	next.Segments = append(append([]ResourceRecoveryTaskConsumerWALSegmentV1(nil), manifest.Segments...), intent.Sealed)
	next.ActiveSegmentID = intent.NextActiveSegmentID
	next.ActiveFileName = intent.NextActiveFileName
	next.ActiveFirstSequence = intent.Sealed.LastSequence+1
	if err := CreateActiveResourceRecoveryTaskConsumerWALSegmentV1(dir, intent.NextActiveSegmentID, intent.NextActiveFileName); err != nil { t.Fatal(err) }
	if err := persistWALActiveCreationOwnerV1(dir, intent.NextActiveFileName, intent.ActiveCreationToken); err != nil { t.Fatal(err) }
	if err := store.CompareAndSwap(ctx, manifest.Generation, next); err != nil { t.Fatal(err) }
	// Retirement refuses to unlink a token-bearing intent that does not bind
	// the exact source and target manifests, so re-seal the intent with them.
	persisted, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	intent.SourceManifestHash, err = WALManifestDigestV1(manifest)
	if err != nil { t.Fatal(err) }
	intent.TargetManifestHash, err = WALManifestDigestV1(persisted)
	if err != nil { t.Fatal(err) }
	intent.Phase = ResourceRecoveryTaskConsumerWALRotationCommittedV1
	rewriteWALRotationIntentV1(t, ctx, dir, intent)
}

func TestRetireCommittedWALRotationIntentV1RemovesOnlyProvenCommit(t *testing.T) {
	ctx, dir, store, intent := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1, false)
	commitWALRotationIntentForRetirementTest(t, ctx, dir, store, intent)
	if err := RetireCommittedFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, store); err != nil { t.Fatal(err) }
	if _, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("committed intent was not retired: %v", err)
	}
	// Retirement is idempotent after the journal entry has been removed.
	if err := RetireCommittedFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, store); err != nil { t.Fatal(err) }
}

func TestRetireCommittedWALRotationIntentV1PreservesUnprovenIntent(t *testing.T) {
	ctx, dir, store, _ := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1, false)
	if err := RetireCommittedFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, store); err == nil {
		t.Fatal("retired an intent not proven committed by the manifest")
	}
	if _, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir); err != nil {
		t.Fatalf("unproven intent was removed: %v", err)
	}
}

func TestRetireCommittedWALRotationIntentV1DoesNotStealLock(t *testing.T) {
	ctx, dir, store, intent := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1, false)
	commitWALRotationIntentForRetirementTest(t, ctx, dir, store, intent)
	lockPath := filepath.Join(dir, ".wal-rotation.lock")
	if err := os.WriteFile(lockPath, []byte("possibly-live-owner"), 0600); err != nil { t.Fatal(err) }
	if err := RetireCommittedFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, store); err == nil {
		t.Fatal("retirement stole an existing rotation lock")
	}
	if _, err := os.Stat(lockPath); err != nil { t.Fatalf("retirement removed pre-existing lock: %v", err) }
	if _, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir); err != nil {
		t.Fatalf("retirement removed committed intent despite lock conflict: %v", err)
	}
}


func TestRecoverFileWALRotationV1RejectsSealedDigestMismatchWithoutPublishing(t *testing.T) {
	ctx, dir, store, intent := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1, true)
	sealedPath := filepath.Join(dir, intent.Sealed.FileName)
	data, err := os.ReadFile(sealedPath)
	if err != nil { t.Fatal(err) }
	data[len(data)-1] ^= 0xff
	if err := os.WriteFile(sealedPath, data, 0600); err != nil { t.Fatal(err) }
	if _, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, store, dir); err == nil {
		t.Fatal("recovery accepted a sealed WAL digest mismatch")
	}
	manifest, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if manifest.Generation != intent.SourceGeneration || manifest.ActiveSegmentID != intent.Sealed.ID {
		t.Fatalf("digest failure changed authoritative manifest: %+v", manifest)
	}
}

func TestRecoverFileWALRotationV1RejectsUnexpectedManifestGeneration(t *testing.T) {
	ctx, dir, store, intent := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1, true)
	manifest, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	// Simulate a different valid writer winning the source-generation CAS:
	// it seals the same source Active but publishes a different replacement.
	manifest.Generation = intent.TargetGeneration
	manifest.Segments = append(manifest.Segments, intent.Sealed)
	manifest.ActiveSegmentID = "alien-active"
	manifest.ActiveFileName = "alien-active.wal"
	manifest.ActiveFirstSequence = intent.Sealed.LastSequence + 1
	if err := store.CompareAndSwap(ctx, intent.SourceGeneration, manifest); err != nil { t.Fatal(err) }
	if _, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, store, dir); err == nil {
		t.Fatal("recovery accepted a target-generation manifest that did not match its intent")
	}
	persisted, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if persisted.Generation != intent.TargetGeneration || persisted.ActiveSegmentID != "alien-active" {
		t.Fatalf("recovery modified unrelated committed manifest: %+v", persisted)
	}
}

func TestRecoverFileWALRotationV1RejectsNonEmptyReplacementActive(t *testing.T) {
	ctx, dir, store, intent := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1, true)
	activePath := filepath.Join(dir, intent.NextActiveFileName)
	if err := os.WriteFile(activePath, []byte("unexpected"), 0600); err != nil { t.Fatal(err) }
	if _, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, store, dir); err == nil {
		t.Fatal("recovery accepted a replacement active file containing data")
	}
	manifest, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if manifest.Generation != intent.SourceGeneration {
		t.Fatalf("non-empty replacement rejection changed manifest: %+v", manifest)
	}
}

func TestRecoverFileWALRotationV1RefusesOldActiveWriterLock(t *testing.T) {
	ctx, dir, store, intent := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1, true)
	lockPath := filepath.Join(dir, intent.Sealed.FileName) + ".lock"
	if err := os.WriteFile(lockPath, []byte("writer"), 0600); err != nil { t.Fatal(err) }
	if _, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, store, dir); err == nil {
		t.Fatal("recovery proceeded while old active writer lock existed")
	}
	manifest, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if manifest.Generation != intent.SourceGeneration {
		t.Fatalf("writer-lock rejection changed manifest: %+v", manifest)
	}
}


func TestRecoverFileWALRotationV1SurvivesManifestStoreReopen(t *testing.T) {
	for _, phase := range []ResourceRecoveryTaskConsumerWALRotationPhaseV1{
		ResourceRecoveryTaskConsumerWALRotationPreparedV1,
		ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1,
	} {
		t.Run(string(phase), func(t *testing.T) {
			createReplacement := phase == ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1
			ctx, dir, store, intent := prepareInterruptedWALRotationV1(t, phase, createReplacement)
			manifestPath := store.path
			store = nil // Model the previous process and its in-memory store as gone.
			reopened, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(manifestPath)
			if err != nil { t.Fatal(err) }
			got, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, reopened, dir)
			if err != nil { t.Fatal(err) }
			if got.Generation != intent.TargetGeneration || got.ActiveSegmentID != intent.NextActiveSegmentID {
				t.Fatalf("reopened recovery produced unexpected manifest: %+v", got)
			}
			persisted, err := reopened.Load(ctx)
			if err != nil { t.Fatal(err) }
			if !EqualWALManifestBytes(got, persisted) { t.Fatalf("reopened manifest differs from recovery result: got=%+v persisted=%+v", got, persisted) }
			if err := VerifyResourceRecoveryTaskConsumerWALSegmentV1(dir, intent.Sealed); err != nil { t.Fatal(err) }
			frames, consumed, err := DecodeResourceRecoveryTaskConsumerWALFramesV1(mustReadWALFileForRotationTest(t, filepath.Join(dir, intent.Sealed.FileName)))
			if err != nil || consumed == 0 || uint64(len(frames)) != intent.Sealed.FrameCount {
				t.Fatalf("sealed WAL integrity changed across restart: frames=%d consumed=%d err=%v", len(frames), consumed, err)
			}
		})
	}
}

func mustReadWALFileForRotationTest(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	return data
}

func TestRecoverFileWALRotationV1ConcurrentRecoverersSerialize(t *testing.T) {
	ctx, dir, store, intent := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1, true)
	manifestPath := store.path
	storeA, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(manifestPath)
	if err != nil { t.Fatal(err) }
	storeB, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(manifestPath)
	if err != nil { t.Fatal(err) }

	start := make(chan struct{})
	type result struct {
		manifest ResourceRecoveryTaskConsumerWALManifestV1
		err error
	}
	results := make(chan result, 2)
	for _, candidate := range []*FileResourceRecoveryTaskConsumerWALManifestStoreV1{storeA, storeB} {
		go func(s *FileResourceRecoveryTaskConsumerWALManifestStoreV1) {
			<-start
			m, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, s, dir)
			results <- result{manifest:m, err:err}
		}(candidate)
	}
	close(start)
	first, second := <-results, <-results
	successes := 0
	for _, outcome := range []result{first, second} {
		if outcome.err == nil {
			successes++
			if outcome.manifest.Generation != intent.TargetGeneration {
				t.Fatalf("successful recoverer returned wrong generation: %+v", outcome.manifest)
			}
		}
	}
	if successes == 0 {
		t.Fatalf("neither recoverer completed recovery (first=%v second=%v)", first.err, second.err)
	}
	// Depending on scheduling, the second caller either observes the lock
	// and fails closed, or runs after the first caller and verifies the already
	// committed target state idempotently. Both outcomes are valid.
	final, err := storeA.Load(ctx)
	if err != nil { t.Fatal(err) }
	if final.Generation != intent.TargetGeneration || final.ActiveSegmentID != intent.NextActiveSegmentID {
		t.Fatalf("concurrent recovery left unexpected manifest: %+v", final)
	}
	committed, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if committed.Phase != ResourceRecoveryTaskConsumerWALRotationCommittedV1 {
		t.Fatalf("concurrent recovery did not finalize intent: %+v", committed)
	}
}


func TestRecoverFileWALRotationV1RejectsNonRegularCommittedActivePath(t *testing.T) {
	for _, mode := range []string{"directory", "symlink"} {
		t.Run(mode, func(t *testing.T) {
			ctx, dir, store, intent := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1, false)
			commitWALRotationIntentForRetirementTest(t, ctx, dir, store, intent)
			activePath := filepath.Join(dir, intent.NextActiveFileName)
			if err := os.Remove(activePath); err != nil { t.Fatal(err) }
			switch mode {
			case "directory":
				if err := os.Mkdir(activePath, 0700); err != nil { t.Fatal(err) }
			case "symlink":
				target := filepath.Join(t.TempDir(), "outside.wal")
				if err := os.WriteFile(target, nil, 0600); err != nil { t.Fatal(err) }
				if err := os.Symlink(target, activePath); err != nil { t.Skipf("symlink unavailable: %v", err) }
			}
			if _, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, store, dir); err == nil {
				t.Fatalf("recovery accepted committed active path backed by a %s", mode)
			}
			manifest, err := store.Load(ctx)
			if err != nil { t.Fatal(err) }
			if manifest.Generation != intent.TargetGeneration || manifest.ActiveSegmentID != intent.NextActiveSegmentID {
				t.Fatalf("rejected active path changed committed manifest: %+v", manifest)
			}
			loaded, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir)
			if err != nil { t.Fatal(err) }
			if loaded.Phase != ResourceRecoveryTaskConsumerWALRotationCommittedV1 {
				t.Fatalf("rejected active path changed committed intent: %+v", loaded)
			}
		})
	}
}

func TestRecoverFileWALRotationV1ReconcilesManifestRenameWithUncertainDirectorySync(t *testing.T) {
	ctx, dir, store, intent := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1, true)
	manifest, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	next := manifest
	next.Generation = intent.TargetGeneration
	next.Segments = append(append([]ResourceRecoveryTaskConsumerWALSegmentV1(nil), manifest.Segments...), intent.Sealed)
	next.ActiveSegmentID = intent.NextActiveSegmentID
	next.ActiveFileName = intent.NextActiveFileName
	next.ActiveFirstSequence = intent.Sealed.LastSequence + 1

	injected := errors.New("injected manifest directory sync failure after rename")
	store.syncDirectory = func(string) error { return injected }
	commitErr := store.CompareAndSwap(ctx, intent.SourceGeneration, next)
	if !errors.Is(commitErr, ErrResourceRecoveryTaskConsumerWALManifestDurabilityUncertain) || !errors.Is(commitErr, injected) {
		t.Fatalf("expected uncertain committed Manifest outcome, got %v", commitErr)
	}

	// Drop the old store and reconcile from the on-disk authority, as a new
	// process would after a crash/restart.
	reopened, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(store.path)
	if err != nil { t.Fatal(err) }
	got, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, reopened, dir)
	if err != nil { t.Fatalf("recovery failed to reconcile installed target generation: %v", err) }
	if !walManifestMatchesRotationIntentTargetV1(got, intent) {
		t.Fatalf("recovery returned a manifest not proven by the intent: %+v", got)
	}
	loadedIntent, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if loadedIntent.Phase != ResourceRecoveryTaskConsumerWALRotationCommittedV1 {
		t.Fatalf("intent finalization was not reconciled: %s", loadedIntent.Phase)
	}
	persisted, err := reopened.Load(ctx)
	if err != nil { t.Fatal(err) }
	if !EqualWALManifestBytes(got, persisted) { t.Fatal("recovery result differs from persisted authoritative Manifest") }
}

func TestRecoverFileWALRotationV1ReconcilesUncertainCASInsideRecovery(t *testing.T) {
	ctx, dir, store, intent := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1, true)
	injected := errors.New("injected directory sync failure after recovery CAS rename")
	syncCalls := 0
	store.syncDirectory = func(string) error {
		syncCalls++
		return injected
	}

	// The recovery function itself publishes the target Manifest. Its CAS
	// reports an uncertain result after Rename, then its reconciliation Load
	// must discover the installed target and finish the durable intent.
	got, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, store, dir)
	if err != nil {
		t.Fatalf("recovery did not reconcile its own uncertain CAS result: %v", err)
	}
	if syncCalls != 1 {
		t.Fatalf("expected exactly one injected post-Rename sync failure, got %d", syncCalls)
	}
	if !walManifestMatchesRotationIntentTargetV1(got, intent) {
		t.Fatalf("recovery returned a manifest not proven by intent: %+v", got)
	}
	persisted, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if !EqualWALManifestBytes(got, persisted) {
		t.Fatalf("recovery result differs from persisted Manifest: got=%+v persisted=%+v", got, persisted)
	}
	committed, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if committed.Phase != ResourceRecoveryTaskConsumerWALRotationCommittedV1 {
		t.Fatalf("recovery did not finalize Intent after uncertain CAS: %s", committed.Phase)
	}

	// A second recovery must take the already-committed branch without trying
	// to publish another generation or changing the authoritative bytes.
	second, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, store, dir)
	if err != nil { t.Fatalf("repeated recovery failed: %v", err) }
	if !EqualWALManifestBytes(got, second) {
		t.Fatalf("repeated recovery changed Manifest: first=%+v second=%+v", got, second)
	}
}

func TestRecoverFileWALRotationV1IntentFinalizationFailureIsRetryable(t *testing.T) {
	ctx, dir, store, intent := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1, true)
	injected := errors.New("injected committed intent persistence failure")
	calls := 0
	ops := defaultWALRotationRecoveryOpsV1()
	ops.saveIntent = func(ctx context.Context, directory string, next ResourceRecoveryTaskConsumerWALRotationIntentV1) error {
		calls++
		if next.Phase == ResourceRecoveryTaskConsumerWALRotationCommittedV1 { return injected }
		return SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, directory, next)
	}

	if _, err := recoverFileResourceRecoveryTaskConsumerWALRotationWithOpsV1(ctx, store, dir, ops); !errors.Is(err, injected) {
		t.Fatalf("expected committed Intent finalization failure, got %v", err)
	}
	if calls != 1 { t.Fatalf("expected one injected finalization attempt, got %d", calls) }

	manifest, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if !walManifestMatchesRotationIntentTargetV1(manifest, intent) {
		t.Fatalf("Manifest should remain committed despite journal finalization failure: %+v", manifest)
	}
	stillActive, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if stillActive.Phase != ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1 {
		t.Fatalf("failed finalization unexpectedly changed durable Intent: %s", stillActive.Phase)
	}

	recovered, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, store, dir)
	if err != nil { t.Fatalf("retry after finalization failure did not reconcile: %v", err) }
	if !EqualWALManifestBytes(manifest, recovered) { t.Fatal("retry changed the already committed Manifest") }
	committed, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if committed.Phase != ResourceRecoveryTaskConsumerWALRotationCommittedV1 {
		t.Fatalf("retry did not finalize Intent: %s", committed.Phase)
	}
}


func TestRecoverFileWALRotationV1CancellationAfterActiveCreatedIsRetryable(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, dir, store, intent := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationPreparedV1, false)

	ops := defaultWALRotationRecoveryOpsV1()
	persistedActiveCreated := false
	ops.saveIntent = func(saveCtx context.Context, directory string, next ResourceRecoveryTaskConsumerWALRotationIntentV1) error {
		if err := SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1(saveCtx, directory, next); err != nil {
			return err
		}
		if next.Phase == ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1 {
			persistedActiveCreated = true
			cancel()
		}
		return nil
	}

	if _, err := recoverFileResourceRecoveryTaskConsumerWALRotationWithOpsV1(ctx, store, dir, ops); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation after durable ActiveCreated checkpoint, got %v", err)
	}
	if !persistedActiveCreated {
		t.Fatal("recovery did not persist the ActiveCreated checkpoint before observing cancellation")
	}
	manifest, err := store.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Generation != intent.SourceGeneration {
		t.Fatalf("canceled recovery published the target manifest: %+v", manifest)
	}
	checkpoint, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if checkpoint.Phase != ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1 {
		t.Fatalf("durable checkpoint was not retained: %s", checkpoint.Phase)
	}
	activePath := filepath.Join(dir, intent.NextActiveFileName)
	info, err := os.Stat(activePath)
	if err != nil {
		t.Fatalf("replacement active segment was not retained for retry: %v", err)
	}
	if !info.Mode().IsRegular() || info.Size() != 0 {
		t.Fatalf("replacement active segment is not the expected empty regular file: %+v", info)
	}

	recovered, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(context.Background(), store, dir)
	if err != nil {
		t.Fatalf("retry after cancellation did not complete recovery: %v", err)
	}
	if !walManifestMatchesRotationIntentTargetV1(recovered, intent) {
		t.Fatalf("retry did not publish the intended target manifest: %+v", recovered)
	}
	committed, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if committed.Phase != ResourceRecoveryTaskConsumerWALRotationCommittedV1 {
		t.Fatalf("retry did not finalize the intent: %s", committed.Phase)
	}
}


func TestRecoverFileWALRotationV1SerializesIndependentRecoveryInstances(t *testing.T) {
	ctx, dir, firstStore, intent := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1, true)
	manifestPath := filepath.Join(dir, "wal.manifest.json")
	secondStore, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(manifestPath)
	if err != nil {
		t.Fatal(err)
	}

	enteredFinalization := make(chan struct{})
	allowFinalization := make(chan struct{})
	firstOps := defaultWALRotationRecoveryOpsV1()
	firstOps.saveIntent = func(saveCtx context.Context, directory string, next ResourceRecoveryTaskConsumerWALRotationIntentV1) error {
		if next.Phase == ResourceRecoveryTaskConsumerWALRotationCommittedV1 {
			close(enteredFinalization)
			<-allowFinalization
		}
		return SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1(saveCtx, directory, next)
	}

	type recoveryResult struct {
		manifest ResourceRecoveryTaskConsumerWALManifestV1
		err error
	}
	firstDone := make(chan recoveryResult, 1)
	go func() {
		got, recoverErr := recoverFileResourceRecoveryTaskConsumerWALRotationWithOpsV1(ctx, firstStore, dir, firstOps)
		firstDone <- recoveryResult{manifest: got, err: recoverErr}
	}()

	select {
	case <-enteredFinalization:
	case <-time.After(5 * time.Second):
		t.Fatal("first recovery did not reach the committed-intent checkpoint")
	}

	// A second independently opened store must not enter recovery while the
	// first instance owns the durable rotation lock.
	if _, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, secondStore, dir); err == nil {
		t.Fatal("concurrent recovery unexpectedly passed the rotation lock")
	} else if !errors.Is(err, os.ErrExist) {
		t.Fatalf("concurrent recovery failed for an unexpected reason: %v", err)
	}

	close(allowFinalization)
	var first recoveryResult
	select {
	case first = <-firstDone:
	case <-time.After(5 * time.Second):
		t.Fatal("first recovery did not finish after finalization was released")
	}
	if first.err != nil {
		t.Fatalf("first recovery failed: %v", first.err)
	}
	if !walManifestMatchesRotationIntentTargetV1(first.manifest, intent) {
		t.Fatalf("first recovery did not publish the intended manifest: %+v", first.manifest)
	}

	// Once the first owner releases its lock, the second store can retry. The
	// committed branch must reconcile without advancing the generation.
	retried, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, secondStore, dir)
	if err != nil {
		t.Fatalf("second recovery could not retry after lock release: %v", err)
	}
	if !EqualWALManifestBytes(first.manifest, retried) {
		t.Fatal("retry changed the already committed manifest")
	}
	committed, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if committed.Phase != ResourceRecoveryTaskConsumerWALRotationCommittedV1 {
		t.Fatalf("retry did not preserve committed intent: %s", committed.Phase)
	}
}


func TestRecoverFileWALRotationV1RejectsPreparedIntentWithTargetManifest(t *testing.T) {
	ctx, dir, store, intent := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationPreparedV1, true)
	manifest, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	next := manifest
	next.Generation = intent.TargetGeneration
	next.Segments = append(append([]ResourceRecoveryTaskConsumerWALSegmentV1(nil), manifest.Segments...), intent.Sealed)
	next.ActiveSegmentID = intent.NextActiveSegmentID
	next.ActiveFileName = intent.NextActiveFileName
	next.ActiveFirstSequence = intent.Sealed.LastSequence + 1
	if err := store.CompareAndSwap(ctx, intent.SourceGeneration, next); err != nil {
		t.Fatal(err)
	}

	if _, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, store, dir); err == nil {
		t.Fatal("recovery accepted target manifest paired with impossible Prepared intent")
	}
	loaded, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !EqualWALManifestBytes(loaded, next) {
		t.Fatal("recovery mutated target manifest while rejecting inconsistent intent phase")
	}
	checkpoint, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if checkpoint.Phase != ResourceRecoveryTaskConsumerWALRotationPreparedV1 {
		t.Fatalf("recovery silently normalized impossible intent phase to %q", checkpoint.Phase)
	}
}

func TestRecoverFileWALRotationV1RejectsCommittedIntentWithSourceManifest(t *testing.T) {
	ctx, dir, store, intent := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationCommittedV1, true)
	before, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, store, dir); err == nil {
		t.Fatal("recovery accepted source manifest paired with impossible Committed intent")
	}
	after, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !EqualWALManifestBytes(before, after) {
		t.Fatal("recovery mutated source manifest while rejecting inconsistent intent phase")
	}
	checkpoint, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if checkpoint.Phase != ResourceRecoveryTaskConsumerWALRotationCommittedV1 {
		t.Fatalf("recovery changed inconsistent committed intent phase to %q", checkpoint.Phase)
	}
	_ = intent
}

 
func TestRecoverFileWALRotationV1RejectsActiveReaderLease(t *testing.T) {
 ctx,dir,store,_:=prepareInterruptedWALRotationV1(t,ResourceRecoveryTaskConsumerWALRotationPreparedV1,false)
 lease,err:=AcquireFileResourceRecoveryTaskConsumerWALReaderLeaseV1(dir)
 if err!=nil{t.Fatal(err)}
 defer lease.Release()
 if _,err:=RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx,store,dir);!errors.Is(err,ErrResourceRecoveryTaskConsumerWALActiveReadersV1){t.Fatalf("recovery did not reject reader: %v",err)}
 manifest,err:=store.Load(ctx)
 if err!=nil{t.Fatal(err)}
 if manifest.Generation!=1||manifest.ActiveSegmentID!="active-21"{t.Fatalf("recovery changed manifest: %+v",manifest)}
}

func TestWALRotationV1RecoveryRejectsSameGenerationManifestRewrite(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, "wal.manifest.json")
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(manifestPath)
	if err != nil { t.Fatal(err) }
	current, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if err := CreateActiveResourceRecoveryTaskConsumerWALSegmentV1(dir, "active-1", "active-1.wal"); err != nil { t.Fatal(err) }
	current.Generation++
	current.ActiveSegmentID = "active-1"
	current.ActiveFileName = "active-1.wal"
	current.ActiveFirstSequence = 1
	if err := store.CompareAndSwap(ctx, 0, current); err != nil { t.Fatal(err) }
	writer, err := OpenFileResourceRecoveryTaskConsumerWALAtSequenceV1(filepath.Join(dir, "active-1.wal"), 0)
	if err != nil { t.Fatal(err) }
	for _, payload := range []string{"one", "two"} {
		if _, err := writer.Append([]byte(payload)); err != nil { t.Fatal(err) }
	}
	if err := writer.Close(); err != nil { t.Fatal(err) }

	target, err := RotateFileResourceRecoveryTaskConsumerWALV1(ctx, store, dir, "active-1", "active-1.wal", "active-2", "active-2.wal")
	if err != nil { t.Fatal(err) }
	intent, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	sourceDigest, err := WALManifestDigestV1(current)
	if err != nil { t.Fatal(err) }
	targetDigest, err := WALManifestDigestV1(target)
	if err != nil { t.Fatal(err) }
	if intent.SourceManifestHash != sourceDigest || intent.TargetManifestHash != targetDigest {
		t.Fatalf("rotation intent did not bind exact manifests: %+v", intent)
	}

	// Rewrite a still-valid Manifest at the same generation. Generation-only
	// recovery would accept this; the durable target digest must reject it.
	target.ActiveFileName = "substituted-active.wal"
	data, err := json.Marshal(target)
	if err != nil { t.Fatal(err) }
	if err := os.WriteFile(manifestPath, data, 0600); err != nil { t.Fatal(err) }
	if _, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, store, dir); err == nil {
		t.Fatal("rotation recovery accepted a same-generation but different target Manifest")
	}
}

func TestRecoverFileWALRotationV1RejectsSameGenerationSourceManifestRewrite(t *testing.T) {
	ctx, dir, store, intent := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1, true)
	source, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	target := source
	target.Generation = intent.TargetGeneration
	target.Segments = append(append([]ResourceRecoveryTaskConsumerWALSegmentV1(nil), source.Segments...), intent.Sealed)
	target.ActiveSegmentID = intent.NextActiveSegmentID
	target.ActiveFileName = intent.NextActiveFileName
	target.ActiveFirstSequence = intent.Sealed.LastSequence + 1
	intent.SourceManifestHash, err = WALManifestDigestV1(source)
	if err != nil { t.Fatal(err) }
	intent.TargetManifestHash, err = WALManifestDigestV1(target)
	if err != nil { t.Fatal(err) }
	rewriteWALRotationIntentV1(t, ctx, dir, intent)

	// Preserve the source generation while changing a valid manifest field.
	// Generation-only recovery would accept this state and could publish over it.
	source.ActiveFileName = "rewritten-active.wal"
	encoded, err := json.Marshal(source)
	if err != nil { t.Fatal(err) }
	if err := os.WriteFile(store.path, encoded, 0600); err != nil { t.Fatal(err) }
	if _, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, store, dir); err == nil {
		t.Fatal("recovery accepted a same-generation source Manifest rewrite")
	}
	persisted, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if persisted.Generation != intent.SourceGeneration || persisted.ActiveFileName != "rewritten-active.wal" {
		t.Fatalf("digest rejection changed rewritten authoritative Manifest: %+v", persisted)
	}
	loaded, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if loaded.Phase != ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1 {
		t.Fatalf("digest rejection changed durable intent phase: %s", loaded.Phase)
	}
}

func TestRecoverFileWALRotationV1PreservesFutureIntentTimestamp(t *testing.T) {
	ctx, dir, store, intent := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationPreparedV1, false)
	// Simulate a durable timestamp written by a host whose clock is ahead of
	// the recovery host. Phase transitions must not move this timestamp back.
	future := time.Now().UTC().Add(24 * time.Hour)
	intent.Phase = ResourceRecoveryTaskConsumerWALRotationPreparedV1
	intent.UpdatedAt = future
	if err := os.Remove(filepath.Join(dir, ".wal-rotation.intent.json")); err != nil {
		t.Fatal(err)
	}
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, intent); err != nil {
		t.Fatal(err)
	}
	if _, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, store, dir); err != nil {
		t.Fatalf("recovery rejected a valid future-dated intent: %v", err)
	}
	committed, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if committed.Phase != ResourceRecoveryTaskConsumerWALRotationCommittedV1 {
		t.Fatalf("recovery did not commit intent: %s", committed.Phase)
	}
	if committed.UpdatedAt.Before(future) {
		t.Fatalf("recovery moved durable intent timestamp backwards: got %s, want >= %s", committed.UpdatedAt, future)
	}
}


func TestRecoverFileWALRotationV1VerifiesReconstructedTargetDigestBeforeCAS(t *testing.T) {
	for _, corruptTargetDigest := range []bool{false, true} {
		name := "matching target digest"
		if corruptTargetDigest { name = "mismatching target digest" }
		t.Run(name, func(t *testing.T) {
			ctx, dir, store, intent := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1, true)
			source, err := store.Load(ctx)
			if err != nil { t.Fatal(err) }
			target := source
			target.Generation = intent.TargetGeneration
			target.Segments = append(append([]ResourceRecoveryTaskConsumerWALSegmentV1(nil), source.Segments...), intent.Sealed)
			target.ActiveSegmentID = intent.NextActiveSegmentID
			target.ActiveFileName = intent.NextActiveFileName
			target.ActiveFirstSequence = intent.Sealed.LastSequence + 1
			intent.SourceManifestHash, err = WALManifestDigestV1(source)
			if err != nil { t.Fatal(err) }
			intent.TargetManifestHash, err = WALManifestDigestV1(target)
			if err != nil { t.Fatal(err) }
			if corruptTargetDigest { intent.TargetManifestHash[0] ^= 0xff }
			rewriteWALRotationIntentV1(t, ctx, dir, intent)

			got, recoverErr := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, store, dir)
			if corruptTargetDigest {
				if recoverErr == nil { t.Fatal("recovery published a target Manifest whose digest differs from the durable intent") }
				persisted, loadErr := store.Load(ctx)
				if loadErr != nil { t.Fatal(loadErr) }
				if !EqualWALManifestBytes(persisted, source) {
					t.Fatalf("target digest mismatch changed source Manifest: got=%+v want=%+v", persisted, source)
				}
				stillPresent, loadErr := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir)
				if loadErr != nil { t.Fatalf("mismatched intent was not preserved: %v", loadErr) }
				if stillPresent.Phase != ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1 {
					t.Fatalf("recovery changed intent phase after target digest rejection: %s", stillPresent.Phase)
				}
				return
			}
			if recoverErr != nil { t.Fatalf("valid digest-bound recovery failed: %v", recoverErr) }
			if !EqualWALManifestBytes(got, target) {
				t.Fatalf("recovered target differs from digest-bound target: got=%+v want=%+v", got, target)
			}
		})
	}
}

func TestRecoverFileWALRotationV1RefusesActiveCreatedWithoutOwnershipProof(t *testing.T) {
	ctx, dir, store, intent := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1, true)
	ownerPath, err := walActiveCreationOwnerPathV1(dir, intent.NextActiveFileName)
	if err != nil { t.Fatal(err) }
	if err := os.Remove(ownerPath); err != nil { t.Fatal(err) }
	if _, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, store, dir); err == nil {
		t.Fatal("recovery accepted an ActiveCreated file without its token-bound ownership proof")
	}
	manifest, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if manifest.Generation != intent.SourceGeneration {
		t.Fatalf("failed ownership validation changed manifest generation: %d", manifest.Generation)
	}
	if _, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir); err != nil {
		t.Fatalf("failed ownership validation removed intent: %v", err)
	}
}

func TestRecoverFileWALRotationV1RejectsMismatchedOwnershipProof(t *testing.T) {
	ctx, dir, store, intent := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1, true)
	ownerPath, err := walActiveCreationOwnerPathV1(dir, intent.NextActiveFileName)
	if err != nil { t.Fatal(err) }
	if err := os.WriteFile(ownerPath, []byte("ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff\\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, store, dir); err == nil {
		t.Fatal("recovery accepted a mismatched ownership token")
	}
	manifest, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if manifest.Generation != intent.SourceGeneration {
		t.Fatalf("mismatched ownership proof changed manifest generation: %d", manifest.Generation)
	}
}