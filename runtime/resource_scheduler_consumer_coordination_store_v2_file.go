package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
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
type FileResourceRecoveryTaskConsumerCoordinationStoreV2 struct {
	mu sync.Mutex
	path string
	snapshot ResourceRecoveryTaskConsumerCoordinationSnapshotV2
}

func NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path string) (*FileResourceRecoveryTaskConsumerCoordinationStoreV2, error) {
	if path == "" { return nil, fmt.Errorf("coordination store path must not be empty") }
	absolute, err := filepath.Abs(path)
	if err != nil { return nil, fmt.Errorf("resolve coordination store path: %w", err) }
	if err := os.MkdirAll(filepath.Dir(absolute), 0700); err != nil { return nil, fmt.Errorf("create coordination store directory: %w", err) }
	s := &FileResourceRecoveryTaskConsumerCoordinationStoreV2{
		path: absolute,
		snapshot: ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
			Groups: map[string]ResourceRecoveryTaskConsumerGroupState{},
			Leases: map[string]map[string]ResourceRecoveryTaskEventConsumerLease{},
			Owners: []ResourceRecoveryTaskConsumerOwnershipToken{},
			Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
		},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5_000_000_000)
	defer cancel()
	lock, err := acquireResourceRecoveryTaskConsumerFenceFileLock(ctx, absolute+".lock")
	if err != nil { return nil, err }
	defer lock.release()
	if err := s.refreshLocked(); err != nil { return nil, err }
	return s, nil
}

func (s *FileResourceRecoveryTaskConsumerCoordinationStoreV2) cleanupTemporaryFilesLocked() error {
	pattern := filepath.Join(filepath.Dir(s.path), "."+filepath.Base(s.path)+".consumer-coordination-v2-*.tmp")
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return fmt.Errorf("find abandoned coordination temporary files: %w", err)
	}
	for _, name := range matches {
		if err := os.Remove(name); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove abandoned coordination temporary file %q: %w", name, err)
		}
	}
	return nil
}

func (s *FileResourceRecoveryTaskConsumerCoordinationStoreV2) refreshLocked() error {
\t// refreshLocked is called only while the store's cross-instance file lock is held.\n\t// Any matching temporary file is therefore abandoned by a prior interrupted writer.\n\tif err := s.cleanupTemporaryFilesLocked(); err != nil {\n\t\treturn err\n\t}\n	data, err := os.ReadFile(s.path)
	if os.IsNotExist(err) {
		s.snapshot = ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
			Groups: map[string]ResourceRecoveryTaskConsumerGroupState{},
			Leases: map[string]map[string]ResourceRecoveryTaskEventConsumerLease{},
			Owners: []ResourceRecoveryTaskConsumerOwnershipToken{},
			Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
		}
		return nil
	}
	if err != nil { return fmt.Errorf("read coordination snapshot v2: %w", err) }
	if err := os.Chmod(s.path, 0600); err != nil { return fmt.Errorf("secure coordination snapshot v2: %w", err) }
	var envelope resourceRecoveryTaskConsumerCoordinationFileV1Envelope
	if err := json.Unmarshal(data, &envelope); err != nil { return fmt.Errorf("decode coordination snapshot envelope: %w", err) }
	switch envelope.Version {
	case 1:
		var v1 ResourceRecoveryTaskConsumerCoordinationSnapshot
		if err := json.Unmarshal(envelope.Snapshot, &v1); err != nil { return fmt.Errorf("decode v1 coordination snapshot: %w", err) }
		migrated, err := MigrateResourceRecoveryTaskConsumerCoordinationSnapshotV1(v1)
		if err != nil { return fmt.Errorf("migrate v1 coordination snapshot: %w", err) }
		s.snapshot = CloneResourceRecoveryTaskConsumerCoordinationSnapshotV2(migrated)
	case 2:
		var file resourceRecoveryTaskConsumerCoordinationFileV2
		if err := json.Unmarshal(data, &file); err != nil { return fmt.Errorf("decode v2 coordination snapshot: %w", err) }
		if err := ValidateResourceRecoveryTaskConsumerCoordinationSnapshotV2(file.Snapshot); err != nil { return fmt.Errorf("invalid v2 coordination snapshot: %w", err) }
		s.snapshot = CloneResourceRecoveryTaskConsumerCoordinationSnapshotV2(file.Snapshot)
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
	if next.Revision != expected+1 { return fmt.Errorf("next coordination revision must equal expected revision plus one") }
	if err := ctx.Err(); err != nil { return err }
	file := resourceRecoveryTaskConsumerCoordinationFileV2{Version: 2, Snapshot: CloneResourceRecoveryTaskConsumerCoordinationSnapshotV2(next)}
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil { return fmt.Errorf("encode v2 coordination snapshot: %w", err) }
	dir := filepath.Dir(s.path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(s.path)+".consumer-coordination-v2-*.tmp")
	if err != nil { return fmt.Errorf("create v2 coordination temporary file: %w", err) }
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0600); err != nil { _ = tmp.Close(); return fmt.Errorf("secure v2 coordination temporary file: %w", err) }
	if _, err := tmp.Write(data); err != nil { _ = tmp.Close(); return fmt.Errorf("write v2 coordination snapshot: %w", err) }
	if err := tmp.Sync(); err != nil { _ = tmp.Close(); return fmt.Errorf("sync v2 coordination snapshot: %w", err) }
	if err := tmp.Close(); err != nil { return fmt.Errorf("close v2 coordination snapshot: %w", err) }
	if err := ctx.Err(); err != nil { return err }
	if err := replaceRecoveryTaskStoreFile(tmpName, s.path); err != nil { return fmt.Errorf("install v2 coordination snapshot: %w", err) }
	if directory, err := os.Open(dir); err == nil { _ = directory.Sync(); _ = directory.Close() }
	s.snapshot = CloneResourceRecoveryTaskConsumerCoordinationSnapshotV2(next)
	return nil
}

var _ interface {
	Load(context.Context) (ResourceRecoveryTaskConsumerCoordinationSnapshotV2, error)
	CompareAndSwap(context.Context, uint64, ResourceRecoveryTaskConsumerCoordinationSnapshotV2) error
} = (*FileResourceRecoveryTaskConsumerCoordinationStoreV2)(nil)
