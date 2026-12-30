package runtime

import (
	"errors"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type resourceRecoveryTaskConsumerCoordinationFileV2 struct {
	Version int `json:"version"`
	Snapshot ResourceRecoveryTaskConsumerCoordinationSnapshotV2 `json:"snapshot"`
}

type resourceRecoveryTaskConsumerCoordinationFileV1Envelope struct {
	Version int `json:"version"`
	Snapshot json.RawMessage `json:"snapshot"`
}

// FileResourceRecoveryTaskConsumerCoordinationStoreV2 stores multi-consumer
// coordination snapshots. It reads v1 files through a validated migration and
// writes v2 on the next successful compare-and-swap.
type coordinationSnapshotTempFile interface {
	Name() string
	Chmod(os.FileMode) error
	Write([]byte) (int, error)
	Sync() error
	Close() error
}

type FileResourceRecoveryTaskConsumerCoordinationStoreV2 struct {
	mu sync.Mutex
	path string
	snapshot ResourceRecoveryTaskConsumerCoordinationSnapshotV2
	createTemp func(string, string) (coordinationSnapshotTempFile, error)
	replaceFile func(string, string) error
	syncDirectory func(string) error
}

func NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path string) (*FileResourceRecoveryTaskConsumerCoordinationStoreV2, error) {
	if path == "" { return nil, fmt.Errorf("coordination store path must not be empty") }
	absolute, err := filepath.Abs(path)
	if err != nil { return nil, fmt.Errorf("resolve coordination store path: %w", err) }
	if err := os.MkdirAll(filepath.Dir(absolute), 0700); err != nil { return nil, fmt.Errorf("create coordination store directory: %w", err) }
	s := &FileResourceRecoveryTaskConsumerCoordinationStoreV2{
		path: absolute,
		createTemp: func(dir, pattern string) (coordinationSnapshotTempFile, error) {
			return os.CreateTemp(dir, pattern)
		},
		replaceFile: replaceRecoveryTaskStoreFile,
		syncDirectory: syncCoordinationSnapshotDirectory,
		snapshot: ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
			Groups: map[string]ResourceRecoveryTaskConsumerGroupState{},
			Leases: map[string]map[string]ResourceRecoveryTaskEventConsumerLease{},
			Owners: []ResourceRecoveryTaskConsumerOwnershipToken{},
			Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
			Outbox: []ResourceRecoveryTaskConsumerOutboxRecord{},
		},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	lock, err := acquireResourceRecoveryTaskConsumerFenceFileLock(ctx, absolute+".lock")
	if err != nil { return nil, err }
	defer lock.release()
	// Abandoned temporary files can only be left by a previous process.
	// Sweep them once when opening the store, not on every Load/CAS operation.
	if err := s.cleanupTemporaryFilesLocked(); err != nil { return nil, err }
	if err := s.refreshLocked(); err != nil { return nil, err }
	return s, nil
}

func (s *FileResourceRecoveryTaskConsumerCoordinationStoreV2) cleanupTemporaryFilesLocked() error {
	entries, err := os.ReadDir(filepath.Dir(s.path))
	if err != nil {
		return fmt.Errorf("read coordination store directory for temporary-file recovery: %w", err)
	}
	prefix := "." + filepath.Base(s.path) + ".consumer-coordination-v2-"
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), prefix) || !strings.HasSuffix(entry.Name(), ".tmp") {
			continue
		}
		// Do not follow or remove directories and symlinks; only regular temp files
		// created by os.CreateTemp are eligible for cleanup.
		if !entry.Type().IsRegular() {
			continue
		}
		name := filepath.Join(filepath.Dir(s.path), entry.Name())
		if err := os.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove abandoned coordination temporary file %q: %w", name, err)
		}
	}
	return nil
}

func coordinationSnapshotsEqual(left, right ResourceRecoveryTaskConsumerCoordinationSnapshotV2) bool {
	leftJSON, leftErr := json.Marshal(left)
	if leftErr != nil { return false }
	rightJSON, rightErr := json.Marshal(right)
	if rightErr != nil { return false }
	return bytes.Equal(leftJSON, rightJSON)
}

func syncCoordinationSnapshotDirectory(dir string) error {
	if err := syncDirectoryPath(dir); err != nil {
		return fmt.Errorf("sync coordination snapshot directory: %w", err)
	}
	return nil
}

func (s *FileResourceRecoveryTaskConsumerCoordinationStoreV2) refreshLocked() error {
	// refreshLocked is called only while the store's cross-instance file lock is held.
	// Temporary-file cleanup is a constructor-time recovery step; repeating a
	// directory scan for every read and compare-and-swap adds avoidable I/O.
	before, err := os.Lstat(s.path)
	if errors.Is(err, os.ErrNotExist) {
		s.snapshot = ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
			Groups: map[string]ResourceRecoveryTaskConsumerGroupState{},
			Leases: map[string]map[string]ResourceRecoveryTaskEventConsumerLease{},
			Owners: []ResourceRecoveryTaskConsumerOwnershipToken{},
			Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
			Outbox: []ResourceRecoveryTaskConsumerOutboxRecord{},
		}
		return nil
	}
	if err != nil { return fmt.Errorf("inspect coordination snapshot v2 path: %w", err) }
	if !before.Mode().IsRegular() {
		return fmt.Errorf("coordination snapshot v2 path is not a regular file")
	}
	file, err := os.Open(s.path)
	if err != nil { return fmt.Errorf("open coordination snapshot v2: %w", err) }
	defer file.Close()
	opened, err := file.Stat()
	if err != nil { return fmt.Errorf("inspect opened coordination snapshot v2: %w", err) }
	if !opened.Mode().IsRegular() || !os.SameFile(before, opened) {
		return fmt.Errorf("coordination snapshot v2 path identity changed while opening")
	}
	after, err := os.Lstat(s.path)
	if err != nil { return fmt.Errorf("revalidate coordination snapshot v2 path: %w", err) }
	if !after.Mode().IsRegular() || !os.SameFile(opened, after) {
		return fmt.Errorf("coordination snapshot v2 path identity changed while opening")
	}
	data, err := io.ReadAll(file)
	if err != nil { return fmt.Errorf("read coordination snapshot v2: %w", err) }
	// Apply permissions through the verified descriptor, never by resolving the
	// path again after validation (which could have been replaced meanwhile).
	if err := file.Chmod(0600); err != nil { return fmt.Errorf("secure coordination snapshot v2: %w", err) }
	var envelope resourceRecoveryTaskConsumerCoordinationFileV1Envelope
	if err := json.Unmarshal(data, &envelope); err != nil { return fmt.Errorf("decode coordination snapshot envelope: %w", err) }
	switch envelope.Version {
	case 1:
		var v1 ResourceRecoveryTaskConsumerCoordinationSnapshot
		if err := json.Unmarshal(envelope.Snapshot, &v1); err != nil { return fmt.Errorf("decode v1 coordination snapshot: %w", err) }
		migrated, err := MigrateResourceRecoveryTaskConsumerCoordinationSnapshotV1(v1)
		if err != nil { return fmt.Errorf("migrate v1 coordination snapshot: %w", err) }
		// Migration creates a fresh snapshot owned by this store; Load still clones at the API boundary.
		s.snapshot = migrated
	case 2:
		var file resourceRecoveryTaskConsumerCoordinationFileV2
		if err := json.Unmarshal(data, &file); err != nil { return fmt.Errorf("decode v2 coordination snapshot: %w", err) }
		if err := ValidateResourceRecoveryTaskConsumerCoordinationSnapshotV2(file.Snapshot); err != nil { return fmt.Errorf("invalid v2 coordination snapshot: %w", err) }
		// JSON decoding created fresh maps/slices, so the store can take ownership directly.
		s.snapshot = file.Snapshot
	default:
		return fmt.Errorf("unsupported coordination snapshot version %d", envelope.Version)
	}
	return nil
}

func (s *FileResourceRecoveryTaskConsumerCoordinationStoreV2) Load(ctx context.Context) (ResourceRecoveryTaskConsumerCoordinationSnapshotV2, error) {
	if s == nil { return ResourceRecoveryTaskConsumerCoordinationSnapshotV2{}, fmt.Errorf("nil coordination store v2") }
	if ctx == nil { return ResourceRecoveryTaskConsumerCoordinationSnapshotV2{}, fmt.Errorf("nil coordination context") }
	if err := ctx.Err(); err != nil { return ResourceRecoveryTaskConsumerCoordinationSnapshotV2{}, err }
	s.mu.Lock()
	defer s.mu.Unlock()
	lock, err := acquireResourceRecoveryTaskConsumerFenceFileLock(ctx, s.path+".lock")
	if err != nil { return ResourceRecoveryTaskConsumerCoordinationSnapshotV2{}, err }
	defer lock.release()
	if err := s.refreshLocked(); err != nil { return ResourceRecoveryTaskConsumerCoordinationSnapshotV2{}, err }
	if err := ctx.Err(); err != nil { return ResourceRecoveryTaskConsumerCoordinationSnapshotV2{}, err }
	return CloneResourceRecoveryTaskConsumerCoordinationSnapshotV2(s.snapshot), nil
}

func (s *FileResourceRecoveryTaskConsumerCoordinationStoreV2) CompareAndSwap(ctx context.Context, expected uint64, next ResourceRecoveryTaskConsumerCoordinationSnapshotV2) error {
	if s == nil { return fmt.Errorf("nil coordination store v2") }
	if ctx == nil { return fmt.Errorf("nil coordination context") }
	if err := ctx.Err(); err != nil { return err }
	if err := ValidateResourceRecoveryTaskConsumerCoordinationSnapshotV2(next); err != nil { return err }
	s.mu.Lock()
	defer s.mu.Unlock()
	lock, err := acquireResourceRecoveryTaskConsumerFenceFileLock(ctx, s.path+".lock")
	if err != nil { return err }
	defer lock.release()
	if err := s.refreshLocked(); err != nil { return err }
	if s.snapshot.Revision != expected { return fmt.Errorf("coordination revision conflict: expected %d, actual %d", expected, s.snapshot.Revision) }
	if expected == ^uint64(0) {
		return fmt.Errorf("coordination revision overflow: cannot advance beyond %d", expected)
	}
	// refreshLocked replaced the prior snapshot rather than mutating it; retain its
	// top-level value as the immutable comparison baseline without a deep copy.
	currentSnapshot := s.snapshot
	if next.Revision != expected+1 { return fmt.Errorf("next coordination revision must equal expected revision plus one") }
	if err := ctx.Err(); err != nil { return err }
	// Marshal reads next synchronously and does not retain it. The store clones
	// next only after the durable replacement succeeds.
	file := resourceRecoveryTaskConsumerCoordinationFileV2{Version: 2, Snapshot: next}
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil { return fmt.Errorf("encode v2 coordination snapshot: %w", err) }
	dir := filepath.Dir(s.path)
	tmp, err := s.createTemp(dir, "."+filepath.Base(s.path)+".consumer-coordination-v2-*.tmp")
	if err != nil { return fmt.Errorf("create v2 coordination temporary file: %w", err) }
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0600); err != nil { _ = tmp.Close(); return fmt.Errorf("secure v2 coordination temporary file: %w", err) }
	written, err := tmp.Write(data)
	if err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write v2 coordination snapshot: %w", err)
	}
	if written != len(data) {
		_ = tmp.Close()
		return fmt.Errorf("write v2 coordination snapshot: %w", io.ErrShortWrite)
	}
	if err := tmp.Sync(); err != nil { _ = tmp.Close(); return fmt.Errorf("sync v2 coordination snapshot: %w", err) }
	if err := tmp.Close(); err != nil { return fmt.Errorf("close v2 coordination snapshot: %w", err) }
	if err := ctx.Err(); err != nil { return err }
	replaceErr := s.replaceFile(tmpName, s.path)
	if replaceErr != nil {
		// A replacement adapter or filesystem may report an error after the
		// rename has already taken effect. Re-read while still holding the
		// cross-instance lock before deciding whether retrying is safe.
		if refreshErr := s.refreshLocked(); refreshErr != nil {
			return fmt.Errorf("install v2 coordination snapshot failed (%v) and installed state could not be verified: %w", replaceErr, refreshErr)
		}
		switch {
		case coordinationSnapshotsEqual(s.snapshot, next):
			// The requested snapshot is already installed; continue to the
			// directory durability barrier.
		case coordinationSnapshotsEqual(s.snapshot, currentSnapshot):
			return fmt.Errorf("install v2 coordination snapshot: %w", replaceErr)
		default:
			return fmt.Errorf("install v2 coordination snapshot failed (%v); on-disk revision %d differs from previous revision %d and requested revision %d", replaceErr, s.snapshot.Revision, currentSnapshot.Revision, next.Revision)
		}
	} else {
		s.snapshot = CloneResourceRecoveryTaskConsumerCoordinationSnapshotV2(next)
	}
	if err := s.syncDirectory(dir); err != nil {
		return fmt.Errorf("coordination snapshot was installed at revision %d but directory durability is uncertain: %w", next.Revision, err)
	}
	return nil
}

var _ interface {
	Load(context.Context) (ResourceRecoveryTaskConsumerCoordinationSnapshotV2, error)
	CompareAndSwap(context.Context, uint64, ResourceRecoveryTaskConsumerCoordinationSnapshotV2) error
} = (*FileResourceRecoveryTaskConsumerCoordinationStoreV2)(nil)
