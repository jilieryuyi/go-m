package runtime

import (
	"context"
	"fmt"
)

// ResourceRecoveryTaskEventReplayStore atomically snapshots events after a
// cursor and registers a live subscription. Implementations must serialize
// replay snapshotting and subscriber registration with event commits.
type ResourceRecoveryTaskEventReplayStore interface {
	SubscribeTaskEventsFrom(ctx context.Context, filter ResourceRecoveryTaskEventFilter, afterSequence uint64, buffer int) ([]ResourceRecoveryTaskEvent, *ResourceRecoveryTaskEventSubscription, error)
}

func resourceRecoveryEventMatches(filter ResourceRecoveryTaskEventFilter, event ResourceRecoveryTaskEvent) bool {
	if filter.TaskID != "" && filter.TaskID != event.TaskID {
		return false
	}
	if filter.Pool != "" && filter.Pool != event.Pool {
		return false
	}
	if filter.Key != "" && filter.Key != event.Key {
		return false
	}
	return true
}

// SubscribeTaskEventsFrom returns matching durable events with Sequence greater
// than afterSequence and a live subscription installed at the same commit
// boundary. A commit is therefore either in replay or delivered live; it
// cannot fall between the two. The returned replay slice is detached.
func (s *MemoryResourceRecoveryTaskStore) SubscribeTaskEventsFrom(
	ctx context.Context,
	filter ResourceRecoveryTaskEventFilter,
	afterSequence uint64,
	buffer int,
) ([]ResourceRecoveryTaskEvent, *ResourceRecoveryTaskEventSubscription, error) {
	if s == nil {
		return nil, nil, fmt.Errorf("nil recovery task store")
	}
	if ctx == nil {
		return nil, nil, fmt.Errorf("nil recovery task event context")
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if s.dispatcher == nil {
		s.dispatcher = NewResourceRecoveryTaskEventDispatcher()
	}
	replay := make([]ResourceRecoveryTaskEvent, 0)
	for _, event := range s.events {
		if event.Sequence > afterSequence && resourceRecoveryEventMatches(filter, event) {
			replay = append(replay, event)
		}
	}
	sub, err := s.dispatcher.Subscribe(filter, buffer)
	if err != nil {
		return nil, nil, err
	}
	return replay, sub, nil
}

// SubscribeTaskEventsFrom returns matching durable events and installs the
// live subscription under the same store lock used by Save.
func (s *FileResourceRecoveryTaskStore) SubscribeTaskEventsFrom(
	ctx context.Context,
	filter ResourceRecoveryTaskEventFilter,
	afterSequence uint64,
	buffer int,
) ([]ResourceRecoveryTaskEvent, *ResourceRecoveryTaskEventSubscription, error) {
	if s == nil {
		return nil, nil, fmt.Errorf("nil file recovery task store")
	}
	if ctx == nil {
		return nil, nil, fmt.Errorf("nil recovery task event context")
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if s.dispatcher == nil {
		s.dispatcher = NewResourceRecoveryTaskEventDispatcher()
	}
	replay := make([]ResourceRecoveryTaskEvent, 0)
	for _, event := range s.events {
		if event.Sequence > afterSequence && resourceRecoveryEventMatches(filter, event) {
			replay = append(replay, event)
		}
	}
	sub, err := s.dispatcher.Subscribe(filter, buffer)
	if err != nil {
		return nil, nil, err
	}
	return replay, sub, nil
}

// SubscribeTaskEventsFrom exposes atomic replay-to-live handoff through the
// scheduler without requiring callers to depend on a concrete store type.
func (s *ResourceRecoveryScheduler) SubscribeTaskEventsFrom(
	ctx context.Context,
	filter ResourceRecoveryTaskEventFilter,
	afterSequence uint64,
	buffer int,
) ([]ResourceRecoveryTaskEvent, *ResourceRecoveryTaskEventSubscription, error) {
	if s == nil {
		return nil, nil, fmt.Errorf("nil resource recovery scheduler")
	}
	if ctx == nil {
		return nil, nil, fmt.Errorf("nil recovery task event context")
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	store, ok := s.store.(ResourceRecoveryTaskEventReplayStore)
	if !ok {
		return nil, nil, fmt.Errorf("recovery task store does not support atomic event replay subscriptions")
	}
	return store.SubscribeTaskEventsFrom(ctx, filter, afterSequence, buffer)
}

var (
	_ ResourceRecoveryTaskEventReplayStore = (*MemoryResourceRecoveryTaskStore)(nil)
	_ ResourceRecoveryTaskEventReplayStore = (*FileResourceRecoveryTaskStore)(nil)
)
