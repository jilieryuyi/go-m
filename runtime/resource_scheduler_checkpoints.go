package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// ResourceRecoveryTaskEventCheckpoint stores the last durably acknowledged
// event sequence for one logical consumer.
type ResourceRecoveryTaskEventCheckpoint struct {
	ConsumerID string    `json:"consumer_id"`
	Sequence   uint64    `json:"sequence"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// ResourceRecoveryTaskEventCheckpointStore persists consumer progress.
// Save is monotonic: a checkpoint may advance, but never move backwards.
type ResourceRecoveryTaskEventCheckpointStore interface {
	Get(ctx context.Context, consumerID string) (ResourceRecoveryTaskEventCheckpoint, bool, error)
	Save(ctx context.Context, checkpoint ResourceRecoveryTaskEventCheckpoint) error
}

// MemoryResourceRecoveryTaskEventCheckpointStore is the zero-dependency
// in-memory implementation of the checkpoint store.
type MemoryResourceRecoveryTaskEventCheckpointStore struct {
	mu          sync.RWMutex
	checkpoints map[string]ResourceRecoveryTaskEventCheckpoint
}

func NewMemoryResourceRecoveryTaskEventCheckpointStore() *MemoryResourceRecoveryTaskEventCheckpointStore {
	return &MemoryResourceRecoveryTaskEventCheckpointStore{checkpoints: make(map[string]ResourceRecoveryTaskEventCheckpoint)}
}

func (s *MemoryResourceRecoveryTaskEventCheckpointStore) Get(ctx context.Context, consumerID string) (ResourceRecoveryTaskEventCheckpoint, bool, error) {
	if s == nil { return ResourceRecoveryTaskEventCheckpoint{}, false, fmt.Errorf("nil event checkpoint store") }
	if ctx == nil { return ResourceRecoveryTaskEventCheckpoint{}, false, fmt.Errorf("nil event checkpoint context") }
	if err := ctx.Err(); err != nil { return ResourceRecoveryTaskEventCheckpoint{}, false, err }
	if consumerID == "" { return ResourceRecoveryTaskEventCheckpoint{}, false, fmt.Errorf("consumer ID must not be empty") }
	s.mu.RLock()
	checkpoint, ok := s.checkpoints[consumerID]
	s.mu.RUnlock()
	return checkpoint, ok, nil
}

func (s *MemoryResourceRecoveryTaskEventCheckpointStore) Save(ctx context.Context, checkpoint ResourceRecoveryTaskEventCheckpoint) error {
	if s == nil { return fmt.Errorf("nil event checkpoint store") }
	if ctx == nil { return fmt.Errorf("nil event checkpoint context") }
	if err := ctx.Err(); err != nil { return err }
	if checkpoint.ConsumerID == "" { return fmt.Errorf("consumer ID must not be empty") }
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil { return err }
	if s.checkpoints == nil { s.checkpoints = make(map[string]ResourceRecoveryTaskEventCheckpoint) }
	if previous, ok := s.checkpoints[checkpoint.ConsumerID]; ok && checkpoint.Sequence < previous.Sequence {
		return fmt.Errorf("checkpoint sequence cannot move backwards: current %d, requested %d", previous.Sequence, checkpoint.Sequence)
	}
	if checkpoint.UpdatedAt.IsZero() { checkpoint.UpdatedAt = time.Now() }
	s.checkpoints[checkpoint.ConsumerID] = checkpoint
	return nil
}

type resourceRecoveryCheckpointFile struct {
	Version     int                                             `json:"version"`
	Checkpoints map[string]ResourceRecoveryTaskEventCheckpoint `json:"checkpoints"`
}

// FileResourceRecoveryTaskEventCheckpointStore persists consumer checkpoints
// in a versioned JSON file. Concurrent use is supported through one instance;
// independent instances/processes must not write the same path concurrently.
type FileResourceRecoveryTaskEventCheckpointStore struct {
	mu sync.RWMutex
	path string
	checkpoints map[string]ResourceRecoveryTaskEventCheckpoint
}

func NewFileResourceRecoveryTaskEventCheckpointStore(path string) (*FileResourceRecoveryTaskEventCheckpointStore, error) {
	if path == "" { return nil, fmt.Errorf("event checkpoint path must not be empty") }
	absolute, err := filepath.Abs(path)
	if err != nil { return nil, fmt.Errorf("resolve event checkpoint path: %w", err) }
	if err := os.MkdirAll(filepath.Dir(absolute), 0700); err != nil { return nil, fmt.Errorf("create event checkpoint directory: %w", err) }
	s := &FileResourceRecoveryTaskEventCheckpointStore{path:absolute, checkpoints:make(map[string]ResourceRecoveryTaskEventCheckpoint)}
	data, err := os.ReadFile(absolute)
	if err != nil && !errors.Is(err, os.ErrNotExist) { return nil, fmt.Errorf("read event checkpoints: %w", err) }
	if err == nil {
		var snapshot resourceRecoveryCheckpointFile
		if err := json.Unmarshal(data, &snapshot); err != nil { return nil, fmt.Errorf("decode event checkpoints: %w", err) }
		if snapshot.Version != 1 { return nil, fmt.Errorf("unsupported event checkpoint version %d", snapshot.Version) }
		for id, checkpoint := range snapshot.Checkpoints {
			if id == "" || checkpoint.ConsumerID != id { return nil, fmt.Errorf("invalid event checkpoint identity %q", id) }
			s.checkpoints[id] = checkpoint
		}
	}
	if err := os.Chmod(absolute, 0600); err != nil && !errors.Is(err, os.ErrNotExist) { return nil, fmt.Errorf("secure event checkpoint file: %w", err) }
	return s, nil
}

func (s *FileResourceRecoveryTaskEventCheckpointStore) Get(ctx context.Context, consumerID string) (ResourceRecoveryTaskEventCheckpoint, bool, error) {
	if s == nil { return ResourceRecoveryTaskEventCheckpoint{}, false, fmt.Errorf("nil event checkpoint store") }
	if ctx == nil { return ResourceRecoveryTaskEventCheckpoint{}, false, fmt.Errorf("nil event checkpoint context") }
	if err := ctx.Err(); err != nil { return ResourceRecoveryTaskEventCheckpoint{}, false, err }
	if consumerID == "" { return ResourceRecoveryTaskEventCheckpoint{}, false, fmt.Errorf("consumer ID must not be empty") }
	s.mu.RLock()
	checkpoint, ok := s.checkpoints[consumerID]
	s.mu.RUnlock()
	return checkpoint, ok, nil
}

func (s *FileResourceRecoveryTaskEventCheckpointStore) Save(ctx context.Context, checkpoint ResourceRecoveryTaskEventCheckpoint) error {
	if s == nil { return fmt.Errorf("nil event checkpoint store") }
	if ctx == nil { return fmt.Errorf("nil event checkpoint context") }
	if err := ctx.Err(); err != nil { return err }
	if checkpoint.ConsumerID == "" { return fmt.Errorf("consumer ID must not be empty") }
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil { return err }
	if previous, ok := s.checkpoints[checkpoint.ConsumerID]; ok && checkpoint.Sequence < previous.Sequence {
		return fmt.Errorf("checkpoint sequence cannot move backwards: current %d, requested %d", previous.Sequence, checkpoint.Sequence)
	}
	if checkpoint.UpdatedAt.IsZero() { checkpoint.UpdatedAt = time.Now() }
	next := make(map[string]ResourceRecoveryTaskEventCheckpoint, len(s.checkpoints)+1)
	for id, value := range s.checkpoints { next[id] = value }
	next[checkpoint.ConsumerID] = checkpoint
	ids := make([]string, 0, len(next))
	for id := range next { ids = append(ids, id) }
	sort.Strings(ids)
	ordered := make(map[string]ResourceRecoveryTaskEventCheckpoint, len(next))
	for _, id := range ids { ordered[id] = next[id] }
	data, err := json.MarshalIndent(resourceRecoveryCheckpointFile{Version:1, Checkpoints:ordered}, "", "  ")
	if err != nil { return fmt.Errorf("encode event checkpoints: %w", err) }
	if err := ctx.Err(); err != nil { return err }
	dir := filepath.Dir(s.path)
	tmp, err := os.CreateTemp(dir, ".event-checkpoints-*.tmp")
	if err != nil { return fmt.Errorf("create event checkpoint temporary file: %w", err) }
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0600); err != nil { _ = tmp.Close(); return fmt.Errorf("secure event checkpoint temporary file: %w", err) }
	if _, err := tmp.Write(data); err != nil { _ = tmp.Close(); return fmt.Errorf("write event checkpoints: %w", err) }
	if err := tmp.Sync(); err != nil { _ = tmp.Close(); return fmt.Errorf("sync event checkpoints: %w", err) }
	if err := tmp.Close(); err != nil { return fmt.Errorf("close event checkpoints: %w", err) }
	if err := ctx.Err(); err != nil { return err }
	if err := replaceRecoveryTaskStoreFile(tmpName, s.path); err != nil { return fmt.Errorf("install event checkpoints: %w", err) }
	if directory, err := os.Open(dir); err == nil { _ = directory.Sync(); _ = directory.Close() }
	s.checkpoints = next
	return nil
}


 // ResourceRecoveryTaskEventConsumer combines replay, live delivery, and
 // durable acknowledgements for one logical consumer. Next must be called
 // by one goroutine at a time.
 type ResourceRecoveryTaskEventConsumer struct {
	ConsumerID string
	Subscription *ResourceRecoveryTaskEventSubscription
	replay []ResourceRecoveryTaskEvent
	replayIndex int
	lastDelivered uint64
	acknowledged uint64
	mu sync.Mutex
	subscriptionMu sync.Mutex
	closed bool
	checkpoints ResourceRecoveryTaskEventCheckpointStore
	replayStore ResourceRecoveryTaskEventReplayStore
	filter ResourceRecoveryTaskEventFilter
	buffer int
 }

 // OpenResourceRecoveryTaskEventConsumer restores the durable cursor and
 // atomically joins replay to live delivery.
 func OpenResourceRecoveryTaskEventConsumer(ctx context.Context, consumerID string, filter ResourceRecoveryTaskEventFilter, buffer int, replayStore ResourceRecoveryTaskEventReplayStore, checkpoints ResourceRecoveryTaskEventCheckpointStore) (*ResourceRecoveryTaskEventConsumer, error) {
	if ctx == nil { return nil, fmt.Errorf("nil event consumer context") }
	if err := ctx.Err(); err != nil { return nil, err }
	if consumerID == "" { return nil, fmt.Errorf("consumer ID must not be empty") }
	if replayStore == nil { return nil, fmt.Errorf("nil event replay store") }
	if checkpoints == nil { return nil, fmt.Errorf("nil event checkpoint store") }
	checkpoint, ok, err := checkpoints.Get(ctx, consumerID)
	if err != nil { return nil, err }
	var cursor uint64
	if ok { cursor = checkpoint.Sequence }
	replay, sub, err := replayStore.SubscribeTaskEventsFrom(ctx, filter, cursor, buffer)
	if err != nil { return nil, err }
	return &ResourceRecoveryTaskEventConsumer{ConsumerID:consumerID, Subscription:sub, replay:replay, lastDelivered:cursor, acknowledged:cursor, checkpoints:checkpoints, replayStore:replayStore, filter:filter, buffer:buffer}, nil
 }

 // Next returns replay events first, then waits for live events.
 func (c *ResourceRecoveryTaskEventConsumer) Next(ctx context.Context) (ResourceRecoveryTaskEvent, bool, error) {
	if c == nil { return ResourceRecoveryTaskEvent{}, false, fmt.Errorf("nil event consumer") }
	if ctx == nil { return ResourceRecoveryTaskEvent{}, false, fmt.Errorf("nil event consumer context") }
	if err := ctx.Err(); err != nil { return ResourceRecoveryTaskEvent{}, false, err }
	c.mu.Lock()
	defer c.mu.Unlock()
	for {
		c.subscriptionMu.Lock()
		closed := c.closed
		c.subscriptionMu.Unlock()
		if closed {
			return ResourceRecoveryTaskEvent{}, false, nil
		}
		if c.replayIndex < len(c.replay) {
			event := c.replay[c.replayIndex]
			c.replayIndex++
			if event.Sequence > c.lastDelivered { c.lastDelivered = event.Sequence }
			return event, true, nil
		}
		c.subscriptionMu.Lock()
		if c.closed {
			c.subscriptionMu.Unlock()
			return ResourceRecoveryTaskEvent{}, false, nil
		}
		subscription := c.Subscription
		c.subscriptionMu.Unlock()
		event, ok, err := subscription.Next(ctx)
		if errors.Is(err, ErrResourceRecoveryTaskEventSubscriptionOverflow) {
			if recoverErr := c.recoverSubscriptionLocked(ctx); recoverErr != nil {
				return ResourceRecoveryTaskEvent{}, false, recoverErr
			}
			continue
		}
		if err != nil || !ok { return ResourceRecoveryTaskEvent{}, ok, err }
		if event.Sequence > c.lastDelivered { c.lastDelivered = event.Sequence }
		return event, true, nil
	}
}

// recoverSubscriptionLocked replaces an overflowed live subscription with
// an atomic replay-plus-live subscription starting after the last delivered
// event. The new subscription is installed before the old one is closed, so
// commits racing with recovery are captured by replay or the new live stream.
func (c *ResourceRecoveryTaskEventConsumer) recoverSubscriptionLocked(ctx context.Context) error {
	if c.replayStore == nil {
		return fmt.Errorf("event consumer has no replay store for overflow recovery")
	}
	replay, subscription, err := c.replayStore.SubscribeTaskEventsFrom(ctx, c.filter, c.lastDelivered, c.buffer)
	if err != nil { return fmt.Errorf("recover event subscription after overflow: %w", err) }
	c.subscriptionMu.Lock()
	if c.closed {
		c.subscriptionMu.Unlock()
		subscription.Close()
		return fmt.Errorf("event consumer is closed")
	}
	previous := c.Subscription
	c.Subscription = subscription
	c.subscriptionMu.Unlock()
	c.replay = replay
	c.replayIndex = 0
	if previous != nil { previous.Close() }
	return nil
}

 // Acknowledge durably advances the cursor only through an event already
 // returned by Next. Applications should acknowledge after processing.
 func (c *ResourceRecoveryTaskEventConsumer) Acknowledge(ctx context.Context, sequence uint64) error {
	if c == nil { return fmt.Errorf("nil event consumer") }
	if ctx == nil { return fmt.Errorf("nil event consumer context") }
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil { return err }
	if sequence < c.acknowledged { return fmt.Errorf("acknowledged sequence cannot move backwards") }
	if sequence > c.lastDelivered { return fmt.Errorf("cannot acknowledge undelivered sequence %d (last delivered %d)", sequence, c.lastDelivered) }
	if sequence == c.acknowledged { return nil }
	if err := c.checkpoints.Save(ctx, ResourceRecoveryTaskEventCheckpoint{ConsumerID:c.ConsumerID, Sequence:sequence}); err != nil { return err }
	c.acknowledged = sequence
	return nil
 }

 // AcknowledgeFenced advances the checkpoint only if the supplied lease
 // still owns its group generation at the checkpoint commit boundary. The
 // backing store must implement the atomic fenced checkpoint capability.
 func (c *ResourceRecoveryTaskEventConsumer) AcknowledgeFenced(ctx context.Context, sequence uint64, lease ResourceRecoveryTaskEventConsumerLease) error {
	if c == nil { return fmt.Errorf("nil event consumer") }
	if ctx == nil { return fmt.Errorf("nil event consumer context") }
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil { return err }
	if lease.ConsumerID != c.ConsumerID { return fmt.Errorf("lease consumer %q does not match event consumer %q", lease.ConsumerID, c.ConsumerID) }
	if sequence < c.acknowledged { return fmt.Errorf("acknowledged sequence cannot move backwards") }
	if sequence > c.lastDelivered { return fmt.Errorf("cannot acknowledge undelivered sequence %d (last delivered %d)", sequence, c.lastDelivered) }
	if sequence == c.acknowledged { return nil }
	fenced, ok := c.checkpoints.(ResourceRecoveryTaskEventFencedCheckpointStore)
	if !ok { return fmt.Errorf("checkpoint store does not support atomic lease fencing") }
	if err := fenced.SaveFenced(ctx, lease, ResourceRecoveryTaskEventCheckpoint{ConsumerID:c.ConsumerID, Sequence:sequence}); err != nil { return err }
	c.acknowledged = sequence
	return nil
 }

 // Close releases the live subscription but retains the durable checkpoint.
 func (c *ResourceRecoveryTaskEventConsumer) Close() {
	if c == nil { return }
	c.subscriptionMu.Lock()
	if c.closed {
		c.subscriptionMu.Unlock()
		return
	}
	c.closed = true
	subscription := c.Subscription
	c.subscriptionMu.Unlock()
	if subscription != nil { subscription.Close() }
 }

var (
	_ ResourceRecoveryTaskEventCheckpointStore = (*MemoryResourceRecoveryTaskEventCheckpointStore)(nil)
	_ ResourceRecoveryTaskEventCheckpointStore = (*FileResourceRecoveryTaskEventCheckpointStore)(nil)
)
