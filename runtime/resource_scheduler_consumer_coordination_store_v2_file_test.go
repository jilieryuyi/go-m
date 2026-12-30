package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestFileCoordinationStoreV2MigratesV1OnReadAndWritesV2(t *testing.T) {
	now := time.Now()
	v1 := ResourceRecoveryTaskConsumerCoordinationSnapshot{
		Revision: 8,
		Groups: map[string]ResourceRecoveryTaskConsumerGroupState{
			"g": {
				GroupID: "g", Revision: 1, Epoch: 1, UpdatedAt: now,
				Members: map[string]ResourceRecoveryTaskConsumerGroupMember{
					"worker-a": {ConsumerID: "worker-a", Generation: 1, JoinedAt: now, HeartbeatAt: now, ExpiresAt: now.Add(time.Hour)},
				},
			},
		},
		Leases: map[string]ResourceRecoveryTaskEventConsumerLease{
			"g": {GroupID: "g", ConsumerID: "worker-a", Generation: 4, ExpiresAt: now.Add(time.Hour), UpdatedAt: now},
		},
		Owners: []ResourceRecoveryTaskConsumerOwnershipToken{},
		Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
	}
	path := filepath.Join(t.TempDir(), "coordination.json")
	data, err := json.Marshal(resourceRecoveryTaskConsumerCoordinationFile{Version: 1, Snapshot: v1})
	if err != nil { t.Fatal(err) }
	if err := os.WriteFile(path, data, 0600); err != nil { t.Fatal(err) }

	store, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
	if err != nil { t.Fatal(err) }
	loaded, err := store.Load(context.Background())
	if err != nil { t.Fatal(err) }
	if loaded.Revision != 8 || loaded.Leases["g"]["worker-a"].Generation != 4 {
		t.Fatalf("unexpected migrated snapshot: revision=%d leases=%+v", loaded.Revision, loaded.Leases)
	}
	loaded.Revision++
	if err := store.CompareAndSwap(context.Background(), 8, loaded); err != nil { t.Fatal(err) }

	var envelope struct { Version int `json:"version"` }
	written, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	if err := json.Unmarshal(written, &envelope); err != nil { t.Fatal(err) }
	if envelope.Version != 2 { t.Fatalf("persisted version = %d, want 2", envelope.Version) }
	info, err := os.Stat(path)
	if err != nil { t.Fatal(err) }
	if hostEnforcesPosixFileModes() && info.Mode().Perm() != 0600 { t.Fatalf("file permissions = %o, want 600", info.Mode().Perm()) }
}

func TestFileCoordinationStoreV2RoundTripsMultipleConsumerLeases(t *testing.T) {
	now := time.Now()
	path := filepath.Join(t.TempDir(), "coordination.json")
	store, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
	if err != nil { t.Fatal(err) }
	next := ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
		Revision: 1,
		Groups: map[string]ResourceRecoveryTaskConsumerGroupState{
			"g": {
				GroupID: "g", Revision: 1, Epoch: 1,
				Members: map[string]ResourceRecoveryTaskConsumerGroupMember{
					"a": {ConsumerID: "a", Generation: 1, JoinedAt: now, HeartbeatAt: now, ExpiresAt: now.Add(time.Hour)},
					"b": {ConsumerID: "b", Generation: 1, JoinedAt: now, HeartbeatAt: now, ExpiresAt: now.Add(time.Hour)},
				},
			},
		},
		Leases: map[string]map[string]ResourceRecoveryTaskEventConsumerLease{
			"g": {
				"a": {GroupID: "g", ConsumerID: "a", Generation: 2, ExpiresAt: now.Add(time.Hour), UpdatedAt: now},
				"b": {GroupID: "g", ConsumerID: "b", Generation: 5, ExpiresAt: now.Add(time.Hour), UpdatedAt: now},
			},
		},
		Owners: []ResourceRecoveryTaskConsumerOwnershipToken{},
		Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
	}
	if err := store.CompareAndSwap(context.Background(), 0, next); err != nil { t.Fatal(err) }
	reopened, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
	if err != nil { t.Fatal(err) }
	got, err := reopened.Load(context.Background())
	if err != nil { t.Fatal(err) }
	if len(got.Leases["g"]) != 2 || got.Leases["g"]["b"].Generation != 5 {
		t.Fatalf("multi-consumer leases did not round-trip: %+v", got.Leases)
	}
}

func TestFileCoordinationStoreV2RejectsUnknownVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "coordination.json")
	if err := os.WriteFile(path, []byte("{\"version\":99,\"snapshot\":{}}"), 0600); err != nil { t.Fatal(err) }
	if _, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path); err == nil {
		t.Fatal("unknown snapshot version accepted")
	}
}


func TestFileCoordinationStoreV2IndependentInstancesCASHasSingleWinner(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "coordination.json")

	// Seed a fully valid aggregate using the shared fixture, then persist it
	// through the file store so both instances start from the same revision.
	memory, _, _, _ := newV2HandoffFixture(t)
	initial, err := memory.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	first, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.CompareAndSwap(ctx, 0, initial); err != nil {
		t.Fatalf("seed file store: %v", err)
	}
	second, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
	if err != nil {
		t.Fatal(err)
	}

	firstSnapshot, err := first.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	secondSnapshot, err := second.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if firstSnapshot.Revision != secondSnapshot.Revision {
		t.Fatalf("instances loaded different revisions: %d and %d", firstSnapshot.Revision, secondSnapshot.Revision)
	}
	firstSnapshot.Revision++
	secondSnapshot.Revision++

	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for _, attempt := range []struct {
		store *FileResourceRecoveryTaskConsumerCoordinationStoreV2
		next  ResourceRecoveryTaskConsumerCoordinationSnapshotV2
	}{
		{store: first, next: firstSnapshot},
		{store: second, next: secondSnapshot},
	} {
		wg.Add(1)
		go func(store *FileResourceRecoveryTaskConsumerCoordinationStoreV2, next ResourceRecoveryTaskConsumerCoordinationSnapshotV2) {
			defer wg.Done()
			<-start
			results <- store.CompareAndSwap(ctx, initial.Revision, next)
		}(attempt.store, attempt.next)
	}
	close(start)
	wg.Wait()
	close(results)

	successes := 0
	conflicts := 0
	for err := range results {
		if err == nil {
			successes++
		} else if strings.Contains(err.Error(), "revision conflict") {
			conflicts++
		} else {
			t.Fatalf("unexpected CAS error: %v", err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("CAS outcomes: successes=%d conflicts=%d, want 1 each", successes, conflicts)
	}

	reopened, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
	if err != nil {
		t.Fatal(err)
	}
	final, err := reopened.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if final.Revision != initial.Revision+1 {
		t.Fatalf("persisted revision = %d, want %d", final.Revision, initial.Revision+1)
	}
	if err := ValidateResourceRecoveryTaskConsumerCoordinationSnapshotV2(final); err != nil {
		t.Fatalf("persisted snapshot is invalid: %v", err)
	}
}


func TestFileCoordinationStoreV2LoadHonorsCanceledContextWhileWaitingForLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "coordination.json")
	store, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
	if err != nil {
		t.Fatal(err)
	}
	lockPath := path + ".lock"
	if err := os.Mkdir(lockPath, 0700); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(lockPath)

	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		_, err := store.Load(ctx)
		result <- err
	}()
	time.Sleep(25 * time.Millisecond)
	cancel()
	if err := <-result; err != context.Canceled {
		t.Fatalf("Load error = %v, want context.Canceled", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("canceled Load unexpectedly created or changed snapshot: stat err = %v", err)
	}
}

func TestFileCoordinationStoreV2CompareAndSwapHonorsDeadlineWhileWaitingForLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "coordination.json")
	store, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
	if err != nil {
		t.Fatal(err)
	}
	lockPath := path + ".lock"
	if err := os.Mkdir(lockPath, 0700); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(lockPath)

	next := ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
		Revision: 1,
		Groups: map[string]ResourceRecoveryTaskConsumerGroupState{},
		Leases: map[string]map[string]ResourceRecoveryTaskEventConsumerLease{},
		Owners: []ResourceRecoveryTaskConsumerOwnershipToken{},
		Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Millisecond)
	defer cancel()
	err = store.CompareAndSwap(ctx, 0, next)
	if err != context.DeadlineExceeded {
		t.Fatalf("CompareAndSwap error = %v, want context.DeadlineExceeded", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("timed-out CompareAndSwap unexpectedly created or changed snapshot: stat err = %v", err)
	}
}


func TestFileCoordinationStoreV2CleansOnlyItsAbandonedTemporaryFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "coordination.json")
	ownTemp := filepath.Join(dir, ".coordination.json.consumer-coordination-v2-abandoned.tmp")
	otherTemp := filepath.Join(dir, ".other-store.consumer-coordination-v2-active.tmp")
	for _, name := range []string{ownTemp, otherTemp} {
		if err := os.WriteFile(name, []byte("incomplete"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	// Recovery cleanup runs when a process opens the store, not on every
	// operation of an already-open instance.
	reopened, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
	if err != nil {
		t.Fatalf("reopen after abandoned temp file: %v", err)
	}
	if _, err := reopened.Load(context.Background()); err != nil {
		t.Fatalf("Load after abandoned temp file: %v", err)
	}
	if _, err := os.Stat(ownTemp); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("store-owned abandoned temporary file still exists: %v", err)
	}
	if data, err := os.ReadFile(otherTemp); err != nil || string(data) != "incomplete" {
		t.Fatalf("unrelated temporary file was changed: data=%q err=%v", data, err)
	}
}


func TestFileCoordinationStoreV2ReportsDirectorySyncFailureAfterInstall(t *testing.T) {
	path := filepath.Join(t.TempDir(), "coordination.json")
	store, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
	if err != nil {
		t.Fatal(err)
	}
	store.syncDirectory = func(string) error {
		return errors.New("injected directory sync failure")
	}
	next := ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
			Revision: 1,
		Groups: map[string]ResourceRecoveryTaskConsumerGroupState{},
		Leases: map[string]map[string]ResourceRecoveryTaskEventConsumerLease{},
		Owners: []ResourceRecoveryTaskConsumerOwnershipToken{},
		Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
	}
	err = store.CompareAndSwap(context.Background(), 0, next)
	if err == nil || !strings.Contains(err.Error(), "durability is uncertain") {
		t.Fatalf("CompareAndSwap error = %v, want explicit uncertain-durability error", err)
	}
	reopened, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := reopened.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.Revision != 1 {
		t.Fatalf("durable revision = %d, want installed revision 1", got.Revision)
	}
	if err := ValidateResourceRecoveryTaskConsumerCoordinationSnapshotV2(got); err != nil {
		t.Fatalf("installed snapshot is invalid: %v", err)
	}
}

func TestFileCoordinationStoreV2TempCleanupTreatsSnapshotNameLiterally(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "[coord].json")
	ownTemp := filepath.Join(dir, ".[coord].json.consumer-coordination-v2-abandoned.tmp")
	if err := os.WriteFile(ownTemp, []byte("partial"), 0600); err != nil {
		t.Fatal(err)
	}
	reopened, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(ownTemp); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("literal-name abandoned temp still exists: %v", err)
	}
}


type failingCoordinationSnapshotTempFile struct {
	*os.File
	failAt string
}

func (f *failingCoordinationSnapshotTempFile) Write(data []byte) (int, error) {
	if f.failAt == "write" {
		return 0, errors.New("injected write failure")
	}
	if f.failAt == "short-write" {
		return len(data) / 2, nil
	}
	return f.File.Write(data)
}

func (f *failingCoordinationSnapshotTempFile) Sync() error {
	if f.failAt == "sync" {
		return errors.New("injected temp sync failure")
	}
	return f.File.Sync()
}

func (f *failingCoordinationSnapshotTempFile) Close() error {
	err := f.File.Close()
	if f.failAt == "close" {
		return errors.Join(err, errors.New("injected close failure"))
	}
	return err
}

func TestFileCoordinationStoreV2PreInstallFailuresPreservePreviousSnapshot(t *testing.T) {
	failurePoints := []string{"create", "write", "short-write", "sync", "close", "replace"}
	for _, failurePoint := range failurePoints {
		t.Run(failurePoint, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "coordination.json")
			store, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
			if err != nil {
				t.Fatal(err)
			}
			initial := ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
				Revision: 1,
				Groups: map[string]ResourceRecoveryTaskConsumerGroupState{},
				Leases: map[string]map[string]ResourceRecoveryTaskEventConsumerLease{},
				Owners: []ResourceRecoveryTaskConsumerOwnershipToken{},
				Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
			}
			if err := store.CompareAndSwap(context.Background(), 0, initial); err != nil {
				t.Fatalf("seed initial snapshot: %v", err)
			}
			next := CloneResourceRecoveryTaskConsumerCoordinationSnapshotV2(initial)
			next.Revision = 2

			switch failurePoint {
			case "create":
				store.createTemp = func(string, string) (coordinationSnapshotTempFile, error) {
					return nil, errors.New("injected create failure")
				}
			case "write", "short-write", "sync", "close":
				store.createTemp = func(dir, pattern string) (coordinationSnapshotTempFile, error) {
					file, err := os.CreateTemp(dir, pattern)
					if err != nil {
						return nil, err
					}
					return &failingCoordinationSnapshotTempFile{File: file, failAt: failurePoint}, nil
				}
			case "replace":
				store.replaceFile = func(string, string) error {
					return errors.New("injected atomic replace failure")
				}
			}

			if err := store.CompareAndSwap(context.Background(), 1, next); err == nil {
				t.Fatal("CompareAndSwap succeeded despite injected pre-install failure")
			}
			reopened, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
			if err != nil {
				t.Fatalf("reopen after %s failure: %v", failurePoint, err)
			}
			got, err := reopened.Load(context.Background())
			if err != nil {
				t.Fatalf("load after %s failure: %v", failurePoint, err)
			}
			if got.Revision != 1 {
				t.Fatalf("persisted revision = %d after %s failure, want old revision 1", got.Revision, failurePoint)
			}
			if err := ValidateResourceRecoveryTaskConsumerCoordinationSnapshotV2(got); err != nil {
				t.Fatalf("old snapshot invalid after %s failure: %v", failurePoint, err)
			}
		})
	}
}

func TestFileCoordinationStoreV2ReconcilesReplacementErrorAgainstDisk(t *testing.T) {
	for _, mode := range []string{"installed", "not-installed", "unreadable"} {
		t.Run(mode, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "coordination.json")
			store, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
			if err != nil { t.Fatal(err) }
			initial := ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
				Revision: 1,
				Groups: map[string]ResourceRecoveryTaskConsumerGroupState{},
				Leases: map[string]map[string]ResourceRecoveryTaskEventConsumerLease{},
				Owners: []ResourceRecoveryTaskConsumerOwnershipToken{},
				Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
			}
			if err := store.CompareAndSwap(context.Background(), 0, initial); err != nil { t.Fatalf("seed snapshot: %v", err) }
			next := CloneResourceRecoveryTaskConsumerCoordinationSnapshotV2(initial)
			next.Revision = 2
			store.replaceFile = func(from, to string) error {
				switch mode {
				case "installed":
					if err := os.Rename(from, to); err != nil { return err }
				case "not-installed":
					// Leave the previous snapshot untouched.
				case "unreadable":
					if err := os.WriteFile(to, []byte("not-json"), 0600); err != nil { return err }
				}
				return errors.New("injected replace result error")
			}
			commitErr := store.CompareAndSwap(context.Background(), 1, next)
			switch mode {
			case "installed":
				if commitErr != nil { t.Fatalf("installed snapshot should reconcile as success, got %v", commitErr) }
				reopened, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
				if err != nil { t.Fatal(err) }
				got, err := reopened.Load(context.Background())
				if err != nil { t.Fatal(err) }
				if got.Revision != 2 { t.Fatalf("revision = %d, want 2", got.Revision) }
			case "not-installed":
				if commitErr == nil || !strings.Contains(commitErr.Error(), "injected replace result error") { t.Fatalf("error = %v, want replacement error", commitErr) }
				reopened, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
				if err != nil { t.Fatal(err) }
				got, err := reopened.Load(context.Background())
				if err != nil { t.Fatal(err) }
				if got.Revision != 1 { t.Fatalf("revision = %d, want old revision 1", got.Revision) }
			case "unreadable":
				if commitErr == nil || !strings.Contains(commitErr.Error(), "could not be verified") { t.Fatalf("error = %v, want explicit uncertain-state error", commitErr) }
			}
		})
	}
}


func TestFileCoordinationStoreV2RejectsRevisionOverflow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "coordination.json")
	maxRevision := ^uint64(0)
	current := ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
		Revision: maxRevision,
		Groups:   map[string]ResourceRecoveryTaskConsumerGroupState{},
		Leases:   map[string]map[string]ResourceRecoveryTaskEventConsumerLease{},
		Owners:   []ResourceRecoveryTaskConsumerOwnershipToken{},
		Effects:  []ResourceRecoveryTaskConsumerFencedEffect{},
	}
	data, err := json.Marshal(resourceRecoveryTaskConsumerCoordinationFileV2{
		Version: 2,
		Snapshot: current,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}

	store, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
	if err != nil {
		t.Fatal(err)
	}
	wrapped := CloneResourceRecoveryTaskConsumerCoordinationSnapshotV2(current)
	// uint64 addition would wrap maxRevision+1 to zero. The store must reject
	// the transition instead of accepting revision zero as a new generation.
	wrapped.Revision = 0
	err = store.CompareAndSwap(context.Background(), maxRevision, wrapped)
	if err == nil || !strings.Contains(err.Error(), "revision overflow") {
		t.Fatalf("CompareAndSwap error = %v, want revision overflow", err)
	}

	reopened, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := reopened.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.Revision != maxRevision {
		t.Fatalf("persisted revision = %d, want %d", got.Revision, maxRevision)
	}
}


func TestFileCoordinationStoreV2SnapshotOwnershipRemainsDetached(t *testing.T) {
	path := filepath.Join(t.TempDir(), "coordination.json")
	store, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
	if err != nil { t.Fatal(err) }
	next := ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
		Revision: 1,
		Groups: map[string]ResourceRecoveryTaskConsumerGroupState{},
		Leases: map[string]map[string]ResourceRecoveryTaskEventConsumerLease{},
		Owners: []ResourceRecoveryTaskConsumerOwnershipToken{},
		Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
		Outbox: []ResourceRecoveryTaskConsumerOutboxRecord{},
	}
	if err := store.CompareAndSwap(context.Background(), 0, next); err != nil { t.Fatal(err) }

	// The file store must retain its own copy even though encoding used the
	// caller's value directly to avoid an unnecessary pre-marshal clone.
	next.Groups["caller-mutation"] = ResourceRecoveryTaskConsumerGroupState{}
	if _, exists := store.snapshot.Groups["caller-mutation"]; exists {
		t.Fatal("caller mutation changed the store-owned snapshot")
	}

	loaded, err := store.Load(context.Background())
	if err != nil { t.Fatal(err) }
	loaded.Groups["load-mutation"] = ResourceRecoveryTaskConsumerGroupState{}
	if _, exists := store.snapshot.Groups["load-mutation"]; exists {
		t.Fatal("Load returned a map shared with the store-owned snapshot")
	}
}

func TestFileCoordinationStoreV2RejectsSymlinkSnapshotWithoutTouchingTarget(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(t.TempDir(), "external.json")
	payload := []byte("{\"version\":99,\"snapshot\":{}}")
	if err := os.WriteFile(target, payload, 0644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "coordination.json")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(link); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("symlink snapshot error = %v, want regular-file refusal", err)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(payload) {
		t.Fatalf("symlink target content changed: %q", got)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if hostEnforcesPosixFileModes() && info.Mode().Perm() != 0644 {
		t.Fatalf("symlink target permissions changed to %o, want 644", info.Mode().Perm())
	}
}

