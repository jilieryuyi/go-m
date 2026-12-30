package runtime

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
)

// ResourceRecoveryTaskEventFilter narrows live task-event subscriptions.
// Empty fields match every value.
type ResourceRecoveryTaskEventFilter struct {
	TaskID string
	Pool   string
	Key    string
}

// ErrResourceRecoveryTaskEventSubscriptionOverflow indicates that a bounded
// live subscription dropped at least one notification. Consumers with durable
// replay support should re-subscribe from their last processed sequence.
var ErrResourceRecoveryTaskEventSubscriptionOverflow = errors.New("task event subscription overflow")

// ResourceRecoveryTaskEventSubscription is a bounded live stream. A slow
// subscriber never blocks task persistence; overflow is signaled so durable
// consumers can recover missed notifications through replay.
type ResourceRecoveryTaskEventSubscription struct {
	Events     <-chan ResourceRecoveryTaskEvent
	channel    chan ResourceRecoveryTaskEvent
	dispatcher *ResourceRecoveryTaskEventDispatcher
	id         uint64
	dropped    uint64
	overflow   chan struct{}
	overflowOnce sync.Once
	once       sync.Once
}

// Dropped returns the number of notifications skipped because the subscriber
// buffer was full.
func (s *ResourceRecoveryTaskEventSubscription) Dropped() uint64 {
	if s == nil {
		return 0
	}
	return atomic.LoadUint64(&s.dropped)
}

// Next waits for one event, subscription closure, or context cancellation.
// It returns (zero, false, nil) when the subscription has been closed.
// A pre-canceled context is checked before reading buffered events.
func (s *ResourceRecoveryTaskEventSubscription) Next(ctx context.Context) (ResourceRecoveryTaskEvent, bool, error) {
	if s == nil {
		return ResourceRecoveryTaskEvent{}, false, errors.New("nil task event subscription")
	}
	if ctx == nil {
		return ResourceRecoveryTaskEvent{}, false, errors.New("nil task event context")
	}
	if err := ctx.Err(); err != nil {
		return ResourceRecoveryTaskEvent{}, false, err
	}
	select {
	case event, ok := <-s.Events:
		if !ok {
			return ResourceRecoveryTaskEvent{}, false, nil
		}
		return event, true, nil
	case <-s.overflow:
		return ResourceRecoveryTaskEvent{}, false, ErrResourceRecoveryTaskEventSubscriptionOverflow
	case <-ctx.Done():
		return ResourceRecoveryTaskEvent{}, false, ctx.Err()
	}
}

// Close unregisters the subscriber and closes its event channel. It is safe
// to call Close more than once.
func (s *ResourceRecoveryTaskEventSubscription) Close() {
	if s == nil || s.dispatcher == nil {
		return
	}
	s.once.Do(func() {
		d := s.dispatcher
		d.mu.Lock()
		if _, ok := d.subscribers[s.id]; ok {
			delete(d.subscribers, s.id)
			close(s.channel)
		}
		d.mu.Unlock()
	})
}

type resourceRecoveryEventSubscriber struct {
	filter       ResourceRecoveryTaskEventFilter
	subscription *ResourceRecoveryTaskEventSubscription
}

// ResourceRecoveryTaskEventDispatcher fans out committed task events without
// allowing a slow subscriber to block the scheduler or task-store writes.
type ResourceRecoveryTaskEventDispatcher struct {
	mu          sync.Mutex
	nextID      uint64
	subscribers map[uint64]resourceRecoveryEventSubscriber
}

func NewResourceRecoveryTaskEventDispatcher() *ResourceRecoveryTaskEventDispatcher {
	return &ResourceRecoveryTaskEventDispatcher{subscribers: make(map[uint64]resourceRecoveryEventSubscriber)}
}

// Subscribe creates a bounded subscription. A non-positive buffer selects
// the default capacity of 16 events.
func (d *ResourceRecoveryTaskEventDispatcher) Subscribe(filter ResourceRecoveryTaskEventFilter, buffer int) (*ResourceRecoveryTaskEventSubscription, error) {
	if d == nil {
		return nil, fmt.Errorf("nil task event dispatcher")
	}
	if buffer <= 0 {
		buffer = 16
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.subscribers == nil {
		d.subscribers = make(map[uint64]resourceRecoveryEventSubscriber)
	}
	d.nextID++
	ch := make(chan ResourceRecoveryTaskEvent, buffer)
	sub := &ResourceRecoveryTaskEventSubscription{
		Events: ch, channel: ch, dispatcher: d, id: d.nextID, overflow: make(chan struct{}),
	}
	d.subscribers[sub.id] = resourceRecoveryEventSubscriber{filter: filter, subscription: sub}
	return sub, nil
}

// Publish delivers an already-committed event. Full subscriber buffers cause
// a counted drop; one slow consumer cannot delay any other consumer.
func (d *ResourceRecoveryTaskEventDispatcher) Publish(event ResourceRecoveryTaskEvent) {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, subscriber := range d.subscribers {
		filter := subscriber.filter
		if filter.TaskID != "" && filter.TaskID != event.TaskID {
			continue
		}
		if filter.Pool != "" && filter.Pool != event.Pool {
			continue
		}
		if filter.Key != "" && filter.Key != event.Key {
			continue
		}
		select {
		case subscriber.subscription.channel <- event:
		default:
			atomic.AddUint64(&subscriber.subscription.dropped, 1)
			subscriber.subscription.overflowOnce.Do(func() {
				close(subscriber.subscription.overflow)
			})
		}
	}
}
