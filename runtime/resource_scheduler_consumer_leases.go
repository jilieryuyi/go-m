package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

var (
	ErrResourceRecoveryConsumerLeaseHeld = errors.New("resource recovery consumer group lease is held")
	ErrResourceRecoveryConsumerLeaseLost = errors.New("resource recovery consumer group lease is no longer owned")
)

// ResourceRecoveryTaskEventConsumerLease is a fenced ownership grant for one
// consumer group. Generation increases whenever ownership changes after expiry.
type ResourceRecoveryTaskEventConsumerLease struct {
	GroupID    string    `json:"group_id"`
	ConsumerID string    `json:"consumer_id"`
	Generation uint64    `json:"generation"`
	ExpiresAt  time.Time `json:"expires_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// ResourceRecoveryTaskEventConsumerLeaseStore atomically grants, renews, and
// releases one active consumer lease per group.
type ResourceRecoveryTaskEventConsumerLeaseStore interface {
	Acquire(ctx context.Context, groupID, consumerID string, ttl time.Duration) (ResourceRecoveryTaskEventConsumerLease, error)
	Renew(ctx context.Context, lease ResourceRecoveryTaskEventConsumerLease, ttl time.Duration) (ResourceRecoveryTaskEventConsumerLease, error)
	Release(ctx context.Context, lease ResourceRecoveryTaskEventConsumerLease) error
}

// ResourceRecoveryTaskEventConsumerLeaseValidator verifies that a lease
// snapshot is still the current, unexpired owner for its group.
type ResourceRecoveryTaskEventConsumerLeaseValidator interface {
	Validate(ctx context.Context, lease ResourceRecoveryTaskEventConsumerLease) error
}

// MemoryResourceRecoveryTaskEventConsumerLeaseStore is a concurrency-safe,
// process-local lease store. It is useful for embedded runtimes and tests.
type MemoryResourceRecoveryTaskEventConsumerLeaseStore struct {
	mu     sync.Mutex
	leases map[string]ResourceRecoveryTaskEventConsumerLease
}

func NewMemoryResourceRecoveryTaskEventConsumerLeaseStore() *MemoryResourceRecoveryTaskEventConsumerLeaseStore {
	return &MemoryResourceRecoveryTaskEventConsumerLeaseStore{leases: make(map[string]ResourceRecoveryTaskEventConsumerLease)}
}

func validateResourceRecoveryConsumerLeaseRequest(ctx context.Context, groupID, consumerID string, ttl time.Duration) error {
	if ctx == nil {
		return fmt.Errorf("nil consumer lease context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if groupID == "" || consumerID == "" {
		return fmt.Errorf("consumer group ID and consumer ID must not be empty")
	}
	if ttl <= 0 {
		return fmt.Errorf("consumer lease TTL must be positive")
	}
	return nil
}

func (s *MemoryResourceRecoveryTaskEventConsumerLeaseStore) Acquire(ctx context.Context, groupID, consumerID string, ttl time.Duration) (ResourceRecoveryTaskEventConsumerLease, error) {
	if s == nil {
		return ResourceRecoveryTaskEventConsumerLease{}, fmt.Errorf("nil consumer lease store")
	}
	if err := validateResourceRecoveryConsumerLeaseRequest(ctx, groupID, consumerID, ttl); err != nil {
		return ResourceRecoveryTaskEventConsumerLease{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return ResourceRecoveryTaskEventConsumerLease{}, err
	}
	if s.leases == nil {
		s.leases = make(map[string]ResourceRecoveryTaskEventConsumerLease)
	}
	now := time.Now()
	current, exists := s.leases[groupID]
	if exists && current.ExpiresAt.After(now) {
		if current.ConsumerID != consumerID {
			return ResourceRecoveryTaskEventConsumerLease{}, fmt.Errorf("%w: group %q owned by %q until %s", ErrResourceRecoveryConsumerLeaseHeld, groupID, current.ConsumerID, current.ExpiresAt.UTC().Format(time.RFC3339Nano))
		}
		current.ExpiresAt = now.Add(ttl)
		current.UpdatedAt = now
		s.leases[groupID] = current
		return current, nil
	}
	generation := uint64(1)
	if exists {
		generation = current.Generation + 1
		if generation == 0 {
			return ResourceRecoveryTaskEventConsumerLease{}, fmt.Errorf("consumer lease generation overflow")
		}
	}
	lease := ResourceRecoveryTaskEventConsumerLease{
		GroupID: groupID, ConsumerID: consumerID, Generation: generation,
		ExpiresAt: now.Add(ttl), UpdatedAt: now,
	}
	s.leases[groupID] = lease
	return lease, nil
}

func (s *MemoryResourceRecoveryTaskEventConsumerLeaseStore) Renew(ctx context.Context, lease ResourceRecoveryTaskEventConsumerLease, ttl time.Duration) (ResourceRecoveryTaskEventConsumerLease, error) {
	if s == nil {
		return ResourceRecoveryTaskEventConsumerLease{}, fmt.Errorf("nil consumer lease store")
	}
	if err := validateResourceRecoveryConsumerLeaseRequest(ctx, lease.GroupID, lease.ConsumerID, ttl); err != nil {
		return ResourceRecoveryTaskEventConsumerLease{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return ResourceRecoveryTaskEventConsumerLease{}, err
	}
	current, ok := s.leases[lease.GroupID]
	if !ok || current.ConsumerID != lease.ConsumerID || current.Generation != lease.Generation || !current.ExpiresAt.After(time.Now()) {
		return ResourceRecoveryTaskEventConsumerLease{}, ErrResourceRecoveryConsumerLeaseLost
	}
	now := time.Now()
	current.ExpiresAt = now.Add(ttl)
	current.UpdatedAt = now
	s.leases[lease.GroupID] = current
	return current, nil
}

func (s *MemoryResourceRecoveryTaskEventConsumerLeaseStore) Validate(ctx context.Context, lease ResourceRecoveryTaskEventConsumerLease) error {
	if s == nil { return fmt.Errorf("nil consumer lease store") }
	if ctx == nil { return fmt.Errorf("nil consumer lease context") }
	if err := ctx.Err(); err != nil { return err }
	if lease.GroupID == "" || lease.ConsumerID == "" || lease.Generation == 0 { return fmt.Errorf("invalid consumer lease identity") }
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil { return err }
	current, ok := s.leases[lease.GroupID]
	if !ok || current.ConsumerID != lease.ConsumerID || current.Generation != lease.Generation || !current.ExpiresAt.After(time.Now()) {
		return ErrResourceRecoveryConsumerLeaseLost
	}
	return nil
}

func (s *MemoryResourceRecoveryTaskEventConsumerLeaseStore) Release(ctx context.Context, lease ResourceRecoveryTaskEventConsumerLease) error {
	if s == nil {
		return fmt.Errorf("nil consumer lease store")
	}
	if ctx == nil {
		return fmt.Errorf("nil consumer lease context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if lease.GroupID == "" || lease.ConsumerID == "" || lease.Generation == 0 {
		return fmt.Errorf("invalid consumer lease identity")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	current, ok := s.leases[lease.GroupID]
	if !ok || current.ConsumerID != lease.ConsumerID || current.Generation != lease.Generation {
		return ErrResourceRecoveryConsumerLeaseLost
	}
	current.ExpiresAt = time.Time{}
	current.UpdatedAt = time.Now()
	s.leases[lease.GroupID] = current
	return nil
}

type resourceRecoveryConsumerLeaseSnapshot struct {
	Version int                                                   `json:"version"`
	Leases  map[string]ResourceRecoveryTaskEventConsumerLease     `json:"leases"`
}

// FileResourceRecoveryTaskEventConsumerLeaseStore persists lease generations
// to a JSON file. A filesystem lock and read-before-mutate refresh serialize
// operations across instances and processes sharing the same local filesystem.
// Stale lock directories require operator inspection.
type FileResourceRecoveryTaskEventConsumerLeaseStore struct {
	mu     sync.Mutex
	path   string
	leases map[string]ResourceRecoveryTaskEventConsumerLease
}

func NewFileResourceRecoveryTaskEventConsumerLeaseStore(path string) (*FileResourceRecoveryTaskEventConsumerLeaseStore, error) {
	if path == "" {
		return nil, fmt.Errorf("consumer lease path must not be empty")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve consumer lease path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(absolute), 0700); err != nil {
		return nil, fmt.Errorf("create consumer lease directory: %w", err)
	}
	s := &FileResourceRecoveryTaskEventConsumerLeaseStore{path: absolute, leases: make(map[string]ResourceRecoveryTaskEventConsumerLease)}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	lock, err := acquireResourceRecoveryTaskConsumerFenceFileLock(ctx, absolute+".lock")
	if err != nil { return nil, err }
	defer lock.release()
	if err := s.refreshLocked(); err != nil { return nil, err }
	return s, nil
}


func (s *FileResourceRecoveryTaskEventConsumerLeaseStore) refreshLocked() error {
	leases := make(map[string]ResourceRecoveryTaskEventConsumerLease)
	data, err := os.ReadFile(s.path)
	if os.IsNotExist(err) { s.leases = leases; return nil }
	if err != nil { return fmt.Errorf("read consumer leases: %w", err) }
	if err := os.Chmod(s.path, 0600); err != nil { return fmt.Errorf("secure consumer lease file: %w", err) }
	var snapshot resourceRecoveryConsumerLeaseSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil { return fmt.Errorf("decode consumer leases: %w", err) }
	if snapshot.Version != 1 { return fmt.Errorf("unsupported consumer lease version %d", snapshot.Version) }
	for groupID, lease := range snapshot.Leases {
		if groupID == "" || lease.GroupID != groupID || lease.ConsumerID == "" || lease.Generation == 0 {
			return fmt.Errorf("invalid consumer lease entry %q", groupID)
		}
		leases[groupID] = lease
	}
	s.leases = leases
	return nil
}

func syncResourceRecoveryConsumerLeaseDirectory(dir string) error {
	directory, err := os.Open(dir)
	if err != nil { return fmt.Errorf("open consumer lease directory: %w", err) }
	if err := directory.Sync(); err != nil {
		_ = directory.Close()
		return fmt.Errorf("sync consumer lease directory: %w", err)
	}
	if err := directory.Close(); err != nil { return fmt.Errorf("close consumer lease directory: %w", err) }
	return nil
}

func (s *FileResourceRecoveryTaskEventConsumerLeaseStore) persistLocked(ctx context.Context, leases map[string]ResourceRecoveryTaskEventConsumerLease) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	ids := make([]string, 0, len(leases))
	for id := range leases {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	ordered := make(map[string]ResourceRecoveryTaskEventConsumerLease, len(leases))
	for _, id := range ids {
		ordered[id] = leases[id]
	}
	data, err := json.MarshalIndent(resourceRecoveryConsumerLeaseSnapshot{Version: 1, Leases: ordered}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode consumer leases: %w", err)
	}
	dir := filepath.Dir(s.path)
	tmp, err := os.CreateTemp(dir, ".consumer-leases-*.tmp")
	if err != nil {
		return fmt.Errorf("create consumer lease temporary file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("secure consumer lease temporary file: %w", err)
	}
	written, err := tmp.Write(data)
	if err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write consumer leases: %w", err)
	}
	if written != len(data) {
		_ = tmp.Close()
		return fmt.Errorf("write consumer leases: %w", io.ErrShortWrite)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync consumer leases: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close consumer leases: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := replaceRecoveryTaskStoreFile(tmpName, s.path); err != nil {
		return fmt.Errorf("install consumer leases: %w", err)
	}
	return syncResourceRecoveryConsumerLeaseDirectory(dir)
}

func (s *FileResourceRecoveryTaskEventConsumerLeaseStore) Acquire(ctx context.Context, groupID, consumerID string, ttl time.Duration) (ResourceRecoveryTaskEventConsumerLease, error) {
	if s == nil {
		return ResourceRecoveryTaskEventConsumerLease{}, fmt.Errorf("nil consumer lease store")
	}
	if err := validateResourceRecoveryConsumerLeaseRequest(ctx, groupID, consumerID, ttl); err != nil {
		return ResourceRecoveryTaskEventConsumerLease{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	lock, err := acquireResourceRecoveryTaskConsumerFenceFileLock(ctx, s.path+".lock")
	if err != nil { return ResourceRecoveryTaskEventConsumerLease{}, err }
	defer lock.release()
	if err := s.refreshLocked(); err != nil { return ResourceRecoveryTaskEventConsumerLease{}, err }
	if err := ctx.Err(); err != nil {
		return ResourceRecoveryTaskEventConsumerLease{}, err
	}
	now := time.Now()
	current, exists := s.leases[groupID]
	if exists && current.ExpiresAt.After(now) && current.ConsumerID != consumerID {
		return ResourceRecoveryTaskEventConsumerLease{}, fmt.Errorf("%w: group %q owned by %q until %s", ErrResourceRecoveryConsumerLeaseHeld, groupID, current.ConsumerID, current.ExpiresAt.UTC().Format(time.RFC3339Nano))
	}
	next := make(map[string]ResourceRecoveryTaskEventConsumerLease, len(s.leases)+1)
	for id, value := range s.leases {
		next[id] = value
	}
	generation := uint64(1)
	if exists {
		generation = current.Generation
		if !current.ExpiresAt.After(now) {
			generation++
			if generation == 0 {
				return ResourceRecoveryTaskEventConsumerLease{}, fmt.Errorf("consumer lease generation overflow")
			}
		}
	}
	lease := ResourceRecoveryTaskEventConsumerLease{GroupID: groupID, ConsumerID: consumerID, Generation: generation, ExpiresAt: now.Add(ttl), UpdatedAt: now}
	next[groupID] = lease
	if err := s.persistLocked(ctx, next); err != nil {
		if refreshErr := s.refreshLocked(); refreshErr != nil { return ResourceRecoveryTaskEventConsumerLease{}, fmt.Errorf("%v; refresh after uncertain persistence failed: %w", err, refreshErr) }
		return ResourceRecoveryTaskEventConsumerLease{}, err
	}
	s.leases = next
	return lease, nil
}

func (s *FileResourceRecoveryTaskEventConsumerLeaseStore) Renew(ctx context.Context, lease ResourceRecoveryTaskEventConsumerLease, ttl time.Duration) (ResourceRecoveryTaskEventConsumerLease, error) {
	if s == nil {
		return ResourceRecoveryTaskEventConsumerLease{}, fmt.Errorf("nil consumer lease store")
	}
	if err := validateResourceRecoveryConsumerLeaseRequest(ctx, lease.GroupID, lease.ConsumerID, ttl); err != nil {
		return ResourceRecoveryTaskEventConsumerLease{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	lock, err := acquireResourceRecoveryTaskConsumerFenceFileLock(ctx, s.path+".lock")
	if err != nil { return ResourceRecoveryTaskEventConsumerLease{}, err }
	defer lock.release()
	if err := s.refreshLocked(); err != nil { return ResourceRecoveryTaskEventConsumerLease{}, err }
	if err := ctx.Err(); err != nil {
		return ResourceRecoveryTaskEventConsumerLease{}, err
	}
	current, ok := s.leases[lease.GroupID]
	if !ok || current.ConsumerID != lease.ConsumerID || current.Generation != lease.Generation || !current.ExpiresAt.After(time.Now()) {
		return ResourceRecoveryTaskEventConsumerLease{}, ErrResourceRecoveryConsumerLeaseLost
	}
	now := time.Now()
	current.ExpiresAt = now.Add(ttl)
	current.UpdatedAt = now
	next := make(map[string]ResourceRecoveryTaskEventConsumerLease, len(s.leases))
	for id, value := range s.leases {
		next[id] = value
	}
	next[lease.GroupID] = current
	if err := s.persistLocked(ctx, next); err != nil {
		if refreshErr := s.refreshLocked(); refreshErr != nil { return ResourceRecoveryTaskEventConsumerLease{}, fmt.Errorf("%v; refresh after uncertain persistence failed: %w", err, refreshErr) }
		return ResourceRecoveryTaskEventConsumerLease{}, err
	}
	s.leases = next
	return current, nil
}

func (s *FileResourceRecoveryTaskEventConsumerLeaseStore) Validate(ctx context.Context, lease ResourceRecoveryTaskEventConsumerLease) error {
	if s == nil { return fmt.Errorf("nil consumer lease store") }
	if ctx == nil { return fmt.Errorf("nil consumer lease context") }
	if err := ctx.Err(); err != nil { return err }
	if lease.GroupID == "" || lease.ConsumerID == "" || lease.Generation == 0 { return fmt.Errorf("invalid consumer lease identity") }
	s.mu.Lock()
	defer s.mu.Unlock()
	lock, err := acquireResourceRecoveryTaskConsumerFenceFileLock(ctx, s.path+".lock")
	if err != nil { return err }
	defer lock.release()
	if err := s.refreshLocked(); err != nil { return err }
	if err := ctx.Err(); err != nil { return err }
	current, ok := s.leases[lease.GroupID]
	if !ok || current.ConsumerID != lease.ConsumerID || current.Generation != lease.Generation || !current.ExpiresAt.After(time.Now()) {
		return ErrResourceRecoveryConsumerLeaseLost
	}
	return nil
}

func (s *FileResourceRecoveryTaskEventConsumerLeaseStore) Release(ctx context.Context, lease ResourceRecoveryTaskEventConsumerLease) error {
	if s == nil {
		return fmt.Errorf("nil consumer lease store")
	}
	if ctx == nil {
		return fmt.Errorf("nil consumer lease context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if lease.GroupID == "" || lease.ConsumerID == "" || lease.Generation == 0 {
		return fmt.Errorf("invalid consumer lease identity")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	lock, err := acquireResourceRecoveryTaskConsumerFenceFileLock(ctx, s.path+".lock")
	if err != nil { return err }
	defer lock.release()
	if err := s.refreshLocked(); err != nil { return err }
	current, ok := s.leases[lease.GroupID]
	if !ok || current.ConsumerID != lease.ConsumerID || current.Generation != lease.Generation {
		return ErrResourceRecoveryConsumerLeaseLost
	}
	next := make(map[string]ResourceRecoveryTaskEventConsumerLease, len(s.leases))
	for id, value := range s.leases {
		next[id] = value
	}
	current.ExpiresAt = time.Time{}
	current.UpdatedAt = time.Now()
	next[lease.GroupID] = current
	if err := s.persistLocked(ctx, next); err != nil {
		if refreshErr := s.refreshLocked(); refreshErr != nil { return fmt.Errorf("%v; refresh after uncertain persistence failed: %w", err, refreshErr) }
		return err
	}
	s.leases = next
	return nil
}

var (
	_ ResourceRecoveryTaskEventConsumerLeaseStore = (*MemoryResourceRecoveryTaskEventConsumerLeaseStore)(nil)
	_ ResourceRecoveryTaskEventConsumerLeaseStore = (*FileResourceRecoveryTaskEventConsumerLeaseStore)(nil)
)
