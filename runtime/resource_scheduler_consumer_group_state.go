package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// ResourceRecoveryTaskConsumerGroupMember is a versioned membership record.
// Generation changes whenever a member identity is replaced in the group.
type ResourceRecoveryTaskConsumerGroupMember struct {
	ConsumerID string    `json:"consumer_id"`
	Generation uint64    `json:"generation"`
	JoinedAt   time.Time `json:"joined_at"`
	HeartbeatAt time.Time `json:"heartbeat_at"`
	ExpiresAt  time.Time `json:"expires_at"`
}

// ResourceRecoveryTaskConsumerGroupState is the durable coordination snapshot.
// Revision protects concurrent writers; Epoch fences successive assignments.
type ResourceRecoveryTaskConsumerGroupState struct {
	GroupID    string                                      `json:"group_id"`
	Revision   uint64                                      `json:"revision"`
	Epoch      uint64                                      `json:"epoch"`
	UpdatedAt  time.Time                                   `json:"updated_at"`
	Members    map[string]ResourceRecoveryTaskConsumerGroupMember `json:"members"`
	Assignment ResourceRecoveryTaskConsumerAssignment     `json:"assignment"`
	Rebalance *ResourceRecoveryTaskConsumerRebalanceSnapshot `json:"rebalance,omitempty"`
}

// ResourceRecoveryTaskConsumerGroupStateStore exposes optimistic concurrency.
// CompareAndSwap must atomically replace a snapshot only at expectedRevision.
type ResourceRecoveryTaskConsumerGroupStateStore interface {
	Load(ctx context.Context, groupID string) (ResourceRecoveryTaskConsumerGroupState, bool, error)
	CompareAndSwap(ctx context.Context, expectedRevision uint64, next ResourceRecoveryTaskConsumerGroupState) error
}

type MemoryResourceRecoveryTaskConsumerGroupStateStore struct {
	mu sync.RWMutex
	groups map[string]ResourceRecoveryTaskConsumerGroupState
}

func NewMemoryResourceRecoveryTaskConsumerGroupStateStore() *MemoryResourceRecoveryTaskConsumerGroupStateStore {
	return &MemoryResourceRecoveryTaskConsumerGroupStateStore{groups: make(map[string]ResourceRecoveryTaskConsumerGroupState)}
}

func cloneResourceRecoveryTaskConsumerGroupState(in ResourceRecoveryTaskConsumerGroupState) ResourceRecoveryTaskConsumerGroupState {
	out := in
	out.Members = make(map[string]ResourceRecoveryTaskConsumerGroupMember, len(in.Members))
	for id, member := range in.Members { out.Members[id] = member }
	out.Assignment = cloneResourceRecoveryTaskConsumerAssignment(in.Assignment)
	if in.Rebalance != nil {
		snapshot := cloneResourceRecoveryTaskConsumerRebalanceSnapshot(*in.Rebalance)
		out.Rebalance = &snapshot
	}
	return out
}

func validateResourceRecoveryTaskConsumerGroupState(state ResourceRecoveryTaskConsumerGroupState) error {
	if state.GroupID == "" { return fmt.Errorf("consumer group ID must not be empty") }
	if state.Revision == 0 { return fmt.Errorf("consumer group revision must be positive") }
	if state.Members == nil { return fmt.Errorf("consumer group members map must not be nil") }
	if state.Assignment.GroupID != "" && state.Assignment.GroupID != state.GroupID {
		return fmt.Errorf("assignment group %q does not match state group %q", state.Assignment.GroupID, state.GroupID)
	}
	if state.Assignment.Epoch > state.Epoch { return fmt.Errorf("assignment epoch exceeds group epoch") }
	if state.Rebalance != nil {
		if state.Rebalance.GroupID != state.GroupID || state.Rebalance.Epoch == 0 || state.Rebalance.Epoch > state.Epoch {
			return fmt.Errorf("invalid persisted rebalance identity or epoch")
		}
		if state.Rebalance.Phase < ResourceRecoveryTaskConsumerRebalancePreparing || state.Rebalance.Phase > ResourceRecoveryTaskConsumerRebalanceAborted {
			return fmt.Errorf("invalid persisted rebalance phase")
		}
		if state.Rebalance.Assignment.GroupID != state.GroupID || state.Rebalance.Assignment.Epoch != state.Rebalance.Epoch {
			return fmt.Errorf("persisted rebalance assignment identity mismatch")
		}
		for member, tasks := range state.Rebalance.PendingRevocations {
			if member == "" { return fmt.Errorf("persisted rebalance contains empty member ID") }
			for _, task := range tasks { if task == "" { return fmt.Errorf("persisted rebalance contains empty task ID") } }
		}
	}
	for id, member := range state.Members {
		if id == "" || member.ConsumerID != id || member.Generation == 0 {
			return fmt.Errorf("invalid consumer group member %q", id)
		}
	}
	return nil
}

func (s *MemoryResourceRecoveryTaskConsumerGroupStateStore) Load(ctx context.Context, groupID string) (ResourceRecoveryTaskConsumerGroupState, bool, error) {
	if s == nil { return ResourceRecoveryTaskConsumerGroupState{}, false, fmt.Errorf("nil consumer group state store") }
	if ctx == nil { return ResourceRecoveryTaskConsumerGroupState{}, false, fmt.Errorf("nil consumer group state context") }
	if err := ctx.Err(); err != nil { return ResourceRecoveryTaskConsumerGroupState{}, false, err }
	if groupID == "" { return ResourceRecoveryTaskConsumerGroupState{}, false, fmt.Errorf("consumer group ID must not be empty") }
	s.mu.RLock()
	state, ok := s.groups[groupID]
	s.mu.RUnlock()
	if !ok { return ResourceRecoveryTaskConsumerGroupState{}, false, nil }
	return cloneResourceRecoveryTaskConsumerGroupState(state), true, nil
}

func (s *MemoryResourceRecoveryTaskConsumerGroupStateStore) CompareAndSwap(ctx context.Context, expectedRevision uint64, next ResourceRecoveryTaskConsumerGroupState) error {
	if s == nil { return fmt.Errorf("nil consumer group state store") }
	if ctx == nil { return fmt.Errorf("nil consumer group state context") }
	if err := ctx.Err(); err != nil { return err }
	if err := validateResourceRecoveryTaskConsumerGroupState(next); err != nil { return err }
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil { return err }
	current, exists := s.groups[next.GroupID]
	actual := uint64(0)
	if exists { actual = current.Revision }
	if actual != expectedRevision { return fmt.Errorf("consumer group revision conflict: expected %d, actual %d", expectedRevision, actual) }
	if expectedRevision == ^uint64(0) { return fmt.Errorf("consumer group revision overflow: cannot advance beyond %d", expectedRevision) }
	if next.Revision != expectedRevision+1 { return fmt.Errorf("next revision must equal expected revision plus one") }
	if exists && next.Epoch < current.Epoch { return fmt.Errorf("consumer group epoch cannot move backwards") }
	s.groups[next.GroupID] = cloneResourceRecoveryTaskConsumerGroupState(next)
	return nil
}

type resourceRecoveryTaskConsumerGroupStateFile struct {
	Version int `json:"version"`
	Groups map[string]ResourceRecoveryTaskConsumerGroupState `json:"groups"`
}

// FileResourceRecoveryTaskConsumerGroupStateStore persists group snapshots.
// A single instance is concurrency-safe; multiple processes must not write the
// same file concurrently without an external file lock or transactional DB.
type FileResourceRecoveryTaskConsumerGroupStateStore struct {
	mu sync.Mutex
	path string
	groups map[string]ResourceRecoveryTaskConsumerGroupState
}

func NewFileResourceRecoveryTaskConsumerGroupStateStore(path string) (*FileResourceRecoveryTaskConsumerGroupStateStore, error) {
	if path == "" { return nil, fmt.Errorf("consumer group state path must not be empty") }
	absolute, err := filepath.Abs(path)
	if err != nil { return nil, fmt.Errorf("resolve consumer group state path: %w", err) }
	if err := os.MkdirAll(filepath.Dir(absolute), 0700); err != nil { return nil, fmt.Errorf("create consumer group state directory: %w", err) }
	s := &FileResourceRecoveryTaskConsumerGroupStateStore{path:absolute, groups:make(map[string]ResourceRecoveryTaskConsumerGroupState)}
	data, err := os.ReadFile(absolute)
	if err != nil && !os.IsNotExist(err) { return nil, fmt.Errorf("read consumer group state: %w", err) }
	if err == nil {
		if err := os.Chmod(absolute, 0600); err != nil { return nil, fmt.Errorf("secure consumer group state file: %w", err) }
		var snapshot resourceRecoveryTaskConsumerGroupStateFile
		if err := json.Unmarshal(data, &snapshot); err != nil { return nil, fmt.Errorf("decode consumer group state: %w", err) }
		if snapshot.Version != 1 { return nil, fmt.Errorf("unsupported consumer group state version %d", snapshot.Version) }
		for id, state := range snapshot.Groups {
			if id != state.GroupID { return nil, fmt.Errorf("consumer group state key mismatch %q", id) }
			if err := validateResourceRecoveryTaskConsumerGroupState(state); err != nil { return nil, fmt.Errorf("invalid consumer group %q: %w", id, err) }
			s.groups[id] = cloneResourceRecoveryTaskConsumerGroupState(state)
		}
	}
	return s, nil
}

func (s *FileResourceRecoveryTaskConsumerGroupStateStore) Load(ctx context.Context, groupID string) (ResourceRecoveryTaskConsumerGroupState, bool, error) {
	if s == nil { return ResourceRecoveryTaskConsumerGroupState{}, false, fmt.Errorf("nil consumer group state store") }
	if ctx == nil { return ResourceRecoveryTaskConsumerGroupState{}, false, fmt.Errorf("nil consumer group state context") }
	if err := ctx.Err(); err != nil { return ResourceRecoveryTaskConsumerGroupState{}, false, err }
	if groupID == "" { return ResourceRecoveryTaskConsumerGroupState{}, false, fmt.Errorf("consumer group ID must not be empty") }
	s.mu.Lock()
	state, ok := s.groups[groupID]
	s.mu.Unlock()
	if !ok { return ResourceRecoveryTaskConsumerGroupState{}, false, nil }
	return cloneResourceRecoveryTaskConsumerGroupState(state), true, nil
}


func syncConsumerGroupStateDirectory(dir string) error {
	directory, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("open consumer group state directory: %w", err)
	}
	if err := directory.Sync(); err != nil {
		_ = directory.Close()
		return fmt.Errorf("sync consumer group state directory: %w", err)
	}
	if err := directory.Close(); err != nil {
		return fmt.Errorf("close consumer group state directory: %w", err)
	}
	return nil
}

func (s *FileResourceRecoveryTaskConsumerGroupStateStore) CompareAndSwap(ctx context.Context, expectedRevision uint64, next ResourceRecoveryTaskConsumerGroupState) error {
	if s == nil { return fmt.Errorf("nil consumer group state store") }
	if ctx == nil { return fmt.Errorf("nil consumer group state context") }
	if err := ctx.Err(); err != nil { return err }
	if err := validateResourceRecoveryTaskConsumerGroupState(next); err != nil { return err }
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil { return err }
	current, exists := s.groups[next.GroupID]
	actual := uint64(0)
	if exists { actual = current.Revision }
	if actual != expectedRevision { return fmt.Errorf("consumer group revision conflict: expected %d, actual %d", expectedRevision, actual) }
	if expectedRevision == ^uint64(0) { return fmt.Errorf("consumer group revision overflow: cannot advance beyond %d", expectedRevision) }
	if next.Revision != expectedRevision+1 { return fmt.Errorf("next revision must equal expected revision plus one") }
	if exists && next.Epoch < current.Epoch { return fmt.Errorf("consumer group epoch cannot move backwards") }
	groups := make(map[string]ResourceRecoveryTaskConsumerGroupState, len(s.groups)+1)
	for id, state := range s.groups { groups[id] = state }
	groups[next.GroupID] = cloneResourceRecoveryTaskConsumerGroupState(next)
	ids := make([]string, 0, len(groups))
	for id := range groups { ids = append(ids, id) }
	sort.Strings(ids)
	ordered := make(map[string]ResourceRecoveryTaskConsumerGroupState, len(groups))
	for _, id := range ids { ordered[id] = groups[id] }
	data, err := json.MarshalIndent(resourceRecoveryTaskConsumerGroupStateFile{Version:1, Groups:ordered}, "", "  ")
	if err != nil { return fmt.Errorf("encode consumer group state: %w", err) }
	if err := ctx.Err(); err != nil { return err }
	dir := filepath.Dir(s.path)
	tmp, err := os.CreateTemp(dir, ".consumer-groups-*.tmp")
	if err != nil { return fmt.Errorf("create consumer group state temporary file: %w", err) }
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0600); err != nil { _ = tmp.Close(); return fmt.Errorf("secure consumer group state temporary file: %w", err) }
	written, err := tmp.Write(data)
	if err != nil { _ = tmp.Close(); return fmt.Errorf("write consumer group state: %w", err) }
	if written != len(data) { _ = tmp.Close(); return fmt.Errorf("write consumer group state: %w", io.ErrShortWrite) }
	if err := tmp.Sync(); err != nil { _ = tmp.Close(); return fmt.Errorf("sync consumer group state: %w", err) }
	if err := tmp.Close(); err != nil { return fmt.Errorf("close consumer group state: %w", err) }
	if err := ctx.Err(); err != nil { return err }
	if err := replaceRecoveryTaskStoreFile(tmpName, s.path); err != nil { return fmt.Errorf("install consumer group state: %w", err) }
	s.groups = groups
	if err := syncConsumerGroupStateDirectory(dir); err != nil {
		return fmt.Errorf("consumer group state revision %d was installed but directory durability is uncertain: %w", next.Revision, err)
	}
	return nil
}

var (
	_ ResourceRecoveryTaskConsumerGroupStateStore = (*MemoryResourceRecoveryTaskConsumerGroupStateStore)(nil)
	_ ResourceRecoveryTaskConsumerGroupStateStore = (*FileResourceRecoveryTaskConsumerGroupStateStore)(nil)
)
