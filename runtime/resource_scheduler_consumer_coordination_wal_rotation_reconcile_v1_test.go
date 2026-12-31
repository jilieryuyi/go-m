package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func prepareWALRotationReconciliationFixtureV1(t *testing.T, dir string) (
	*FileResourceRecoveryTaskConsumerWALManifestStoreV1,
	ResourceRecoveryTaskConsumerWALRotationIntentV1,
	ResourceRecoveryTaskConsumerWALManifestV1,
	ResourceRecoveryTaskConsumerWALManifestV1,
) {
	t.Helper()
	ctx := context.Background()
	// Reconciliation classification is independent of platform directory
	// durability. Keep the fixture's file and lock operations real, but make
	// directory barriers deterministic so Windows directory-handle Sync does
	// not dominate this state-machine test.
	store := &FileResourceRecoveryTaskConsumerWALManifestStoreV1{
		path: filepath.Join(dir, "wal.manifest.json"),
		syncDirectory: func(string) error { return nil },
		lockDirectorySync: func(string) error { return nil },
		createTemp: func(directory, pattern string) (resourceRecoveryTaskConsumerWALManifestTempFileV1, error) {
			return os.CreateTemp(directory, pattern)
		},
		renameFile: os.Rename,
		removeFile: os.Remove,
		removeLock: os.Remove,
		openManifestFile: func(path string) (resourceRecoveryTaskConsumerWALManifestReaderV1, error) {
			return os.Open(path)
		},
	}
	store.persist = store.writeAtomic
	store.loadForReconciliation = func(context.Context) (ResourceRecoveryTaskConsumerWALManifestV1, error) {
		return store.loadUnlocked()
	}
	if err := store.writeAtomic(NewResourceRecoveryTaskConsumerWALManifestV1()); err != nil {
		t.Fatalf("initialize reconciliation fixture Manifest: %v", err)
	}
	// Intent publication is also part of this classification fixture. Keep
	// its atomic temp-file/rename path real while isolating directory fsync,
	// which is exercised by the dedicated durability tests.
	intentOps := defaultWALRotationIntentFileOpsV1()
	intentOps.openDir = func(string) (walRotationIntentDirectoryV1, error) {
		return walRotationIntentTestDirectoryV1{}, nil
	}
	saveIntent := func(next ResourceRecoveryTaskConsumerWALRotationIntentV1) error {
		return saveFileResourceRecoveryTaskConsumerWALRotationIntentWithOpsV1(ctx, dir, next, intentOps)
	}
	source, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	intent := testWALRotationIntentV1(t)
	sealedData := encodeWALRecoveryFramesForTest(t, ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 11, Payload: []byte("eleven")})
	sealed, err := WriteSealedResourceRecoveryTaskConsumerWALSegmentV1(dir, "active-1", "active-1.wal", sealedData)
	if err != nil { t.Fatal(err) }
	intent.Sealed = sealed
	target := source
	target.Generation = source.Generation + 1
	target.Segments = append(append([]ResourceRecoveryTaskConsumerWALSegmentV1(nil), source.Segments...), intent.Sealed)
	target.ActiveSegmentID = intent.NextActiveSegmentID
	target.ActiveFileName = intent.NextActiveFileName
	target.ActiveFirstSequence = intent.Sealed.LastSequence + 1
	intent.SourceGeneration = source.Generation
	intent.TargetGeneration = target.Generation
	intent.SourceManifestHash, err = WALManifestDigestV1(source)
	if err != nil { t.Fatal(err) }
	intent.TargetManifestHash, err = WALManifestDigestV1(target)
	if err != nil { t.Fatal(err) }
	intent.Phase = ResourceRecoveryTaskConsumerWALRotationPreparedV1
	if err := saveIntent(intent); err != nil { t.Fatal(err) }
	return store, intent, source, target
}

func TestWALRotationReconciliationV1ClassifiesDurableBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name string
		phase ResourceRecoveryTaskConsumerWALRotationPhaseV1
		commitManifest bool
		want ResourceRecoveryTaskConsumerWALRotationReconciliationV1
	}{
		{name:"prepared at source", phase:ResourceRecoveryTaskConsumerWALRotationPreparedV1, want:ResourceRecoveryTaskConsumerWALRotationBeforeManifestCommitV1},
		{name:"active created at source", phase:ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1, want:ResourceRecoveryTaskConsumerWALRotationBeforeManifestCommitV1},
		{name:"active created at target", phase:ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1, commitManifest:true, want:ResourceRecoveryTaskConsumerWALRotationManifestCommittedV1},
		{name:"committed at target", phase:ResourceRecoveryTaskConsumerWALRotationCommittedV1, commitManifest:true, want:ResourceRecoveryTaskConsumerWALRotationManifestCommittedV1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx:=context.Background(); dir:=t.TempDir()
			t.Log("reconciliation: prepare durable-boundary fixture")
			store,intent,_,target:=prepareWALRotationReconciliationFixtureV1(t,dir)
			intentOps := defaultWALRotationIntentFileOpsV1()
			intentOps.openDir = func(string) (walRotationIntentDirectoryV1, error) {
				return walRotationIntentTestDirectoryV1{}, nil
			}
			saveIntent := func(next ResourceRecoveryTaskConsumerWALRotationIntentV1) error {
				return saveFileResourceRecoveryTaskConsumerWALRotationIntentWithOpsV1(ctx, dir, next, intentOps)
			}
			if tc.phase != ResourceRecoveryTaskConsumerWALRotationPreparedV1 {
				intent.Phase=ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1
				intent.UpdatedAt=intent.CreatedAt.Add(time.Second)
				if err:=saveIntent(intent); err!=nil { t.Fatal(err) }
				if tc.phase == ResourceRecoveryTaskConsumerWALRotationCommittedV1 {
					intent.Phase=ResourceRecoveryTaskConsumerWALRotationCommittedV1
					intent.UpdatedAt=intent.CreatedAt.Add(2*time.Second)
					if err:=saveIntent(intent); err!=nil { t.Fatal(err) }
				}
			}
			if tc.commitManifest {
				t.Log("reconciliation: install target manifest fixture without exercising manifest lock protocol")
				if err:=store.writeAtomic(target); err!=nil { t.Fatal(err) }
			}
			t.Log("reconciliation: classify durable state")
			got,err:=ReconcileFileResourceRecoveryTaskConsumerWALRotationV1(ctx,dir,store)
			if err!=nil { t.Fatalf("reconcile failed: %v",err) }
			if got.State!=tc.want { t.Fatalf("state=%q want %q",got.State,tc.want) }
			if got.Intent==nil { t.Fatal("reconciliation omitted durable intent evidence") }
		})
	}
}

func TestWALRotationReconciliationV1RejectsImpossiblePhaseAndManifestPair(t *testing.T) {
	ctx:=context.Background(); dir:=t.TempDir()
	store,intent,_,target:=prepareWALRotationReconciliationFixtureV1(t,dir)
	if err:=store.CompareAndSwap(ctx,intent.SourceGeneration,target); err!=nil { t.Fatal(err) }
	got,err:=ReconcileFileResourceRecoveryTaskConsumerWALRotationV1(ctx,dir,store)
	if !errors.Is(err,ErrResourceRecoveryTaskConsumerWALRotationReconciliationConflictV1) {
		t.Fatalf("target Manifest with Prepared intent was not rejected: state=%q err=%v",got.State,err)
	}
	if got.State!=ResourceRecoveryTaskConsumerWALRotationReconciliationConflictV1 { t.Fatalf("state=%q",got.State) }
	if _,statErr:=os.Stat(filepath.Join(dir,".wal-rotation.intent.json")); statErr!=nil {
		t.Fatalf("conflicting intent was modified or removed: %v",statErr)
	}
}

func TestWALRotationReconciliationV1RejectsManifestDigestMismatch(t *testing.T) {
	ctx:=context.Background(); dir:=t.TempDir()
	store,intent,_,target:=prepareWALRotationReconciliationFixtureV1(t,dir)
	if err:=CreateActiveResourceRecoveryTaskConsumerWALSegmentV1(dir,intent.NextActiveSegmentID,intent.NextActiveFileName); err!=nil { t.Fatal(err) }
	intent.Phase=ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1
	intent.UpdatedAt=intent.CreatedAt.Add(time.Second)
	if err:=SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx,dir,intent); err!=nil { t.Fatal(err) }
	if err:=store.CompareAndSwap(ctx,intent.SourceGeneration,target); err!=nil { t.Fatal(err) }
	intentPath:=filepath.Join(dir,".wal-rotation.intent.json")
	raw,err:=os.ReadFile(intentPath); if err!=nil { t.Fatal(err) }
	var persisted ResourceRecoveryTaskConsumerWALRotationIntentV1
	if err:=json.Unmarshal(raw,&persisted); err!=nil { t.Fatal(err) }
	persisted.TargetManifestHash[0]^=0xff
	mutated,err:=json.Marshal(persisted); if err!=nil { t.Fatal(err) }
	if err:=os.WriteFile(intentPath,mutated,0600); err!=nil { t.Fatal(err) }
	got,err:=ReconcileFileResourceRecoveryTaskConsumerWALRotationV1(ctx,dir,store)
	if !errors.Is(err,ErrResourceRecoveryTaskConsumerWALRotationReconciliationConflictV1) {
		t.Fatalf("digest mismatch was not rejected: state=%q err=%v",got.State,err)
	}
}

func TestWALRotationReconciliationV1NoIntentIsIdempotent(t *testing.T) {
	ctx:=context.Background(); dir:=t.TempDir()
	store,err:=OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir,"wal.manifest.json"))
	if err!=nil { t.Fatal(err) }
	for i:=0;i<2;i++ {
		got,err:=ReconcileFileResourceRecoveryTaskConsumerWALRotationV1(ctx,dir,store)
		if err!=nil { t.Fatal(err) }
		if got.State!=ResourceRecoveryTaskConsumerWALRotationNoIntentV1 { t.Fatalf("state=%q",got.State) }
		if got.Intent!=nil { t.Fatal("no-intent result unexpectedly contains intent") }
	}
}

func TestWALRotationReconciliationV1RejectsCanceledContext(t *testing.T) {
	dir:=t.TempDir()
	store,err:=OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir,"wal.manifest.json"))
	if err!=nil { t.Fatal(err) }
	ctx,cancel:=context.WithCancel(context.Background()); cancel()
	if _,err:=ReconcileFileResourceRecoveryTaskConsumerWALRotationV1(ctx,dir,store); !errors.Is(err,context.Canceled) {
		t.Fatalf("canceled context was not preserved: %v",err)
	}
}

func TestWALRotationReconciliationV1RejectsManifestFromDifferentDirectoryWithoutIntent(t *testing.T) {
	ctx := context.Background()
	intentDir := t.TempDir()
	manifestDir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(manifestDir, "wal.manifest.json"))
	if err != nil { t.Fatal(err) }

	// Even the no-intent fast path must enforce that the intent directory and
	// authoritative Manifest belong to one lifecycle namespace.
	if _, err := ReconcileFileResourceRecoveryTaskConsumerWALRotationV1(ctx, intentDir, store); err == nil {
		t.Fatal("reconciliation accepted an intent directory unrelated to the Manifest store")
	}
}
