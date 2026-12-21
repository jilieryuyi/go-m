package runtime

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// ResourceRecoveryTaskEventConsumerLeaseSession maintains one consumer-group
// lease by renewing it periodically until Close or lease loss.
type ResourceRecoveryTaskEventConsumerLeaseSession struct {
	store ResourceRecoveryTaskEventConsumerLeaseStore
	ttl time.Duration
	cancel context.CancelFunc
	done chan struct{}
	lost chan error
	mu sync.RWMutex
	lease ResourceRecoveryTaskEventConsumerLease
	lostErr error
	stopOnce sync.Once
	releaseMu sync.Mutex
	releaseDone bool
}

// StartResourceRecoveryTaskEventConsumerLeaseSession acquires a lease and
// starts its heartbeat loop. A zero heartbeat interval defaults to ttl/3.
func StartResourceRecoveryTaskEventConsumerLeaseSession(
	ctx context.Context,
	store ResourceRecoveryTaskEventConsumerLeaseStore,
	groupID, consumerID string,
	ttl, heartbeatInterval time.Duration,
) (*ResourceRecoveryTaskEventConsumerLeaseSession, error) {
	if store == nil {
		return nil, fmt.Errorf("nil consumer lease store")
	}
	if err := validateResourceRecoveryConsumerLeaseRequest(ctx, groupID, consumerID, ttl); err != nil {
		return nil, err
	}
	if heartbeatInterval == 0 {
		heartbeatInterval = ttl / 3
		if heartbeatInterval <= 0 {
			heartbeatInterval = time.Nanosecond
		}
	}
	if heartbeatInterval <= 0 || heartbeatInterval >= ttl {
		return nil, fmt.Errorf("heartbeat interval must be positive and shorter than lease TTL")
	}
	lease, err := store.Acquire(ctx, groupID, consumerID, ttl)
	if err != nil {
		return nil, err
	}
	return startResourceRecoveryTaskEventConsumerLeaseSessionFromLease(ctx, store, lease, ttl, heartbeatInterval)
}

// startResourceRecoveryTaskEventConsumerLeaseSessionFromLease starts a
// heartbeat for a lease already acquired by the caller.
func startResourceRecoveryTaskEventConsumerLeaseSessionFromLease(
	ctx context.Context,
	store ResourceRecoveryTaskEventConsumerLeaseStore,
	lease ResourceRecoveryTaskEventConsumerLease,
	ttl, heartbeatInterval time.Duration,
) (*ResourceRecoveryTaskEventConsumerLeaseSession, error) {
	if store == nil { return nil, fmt.Errorf("nil consumer lease store") }
	if ctx == nil {
		releaseResourceRecoveryConsumerLeaseAfterStartFailure(store, lease)
		return nil, fmt.Errorf("nil consumer lease session context")
	}
	if ttl <= 0 || heartbeatInterval <= 0 || heartbeatInterval >= ttl {
		releaseResourceRecoveryConsumerLeaseAfterStartFailure(store, lease)
		return nil, fmt.Errorf("invalid consumer lease TTL or heartbeat interval")
	}
	if err := ctx.Err(); err != nil {
		releaseResourceRecoveryConsumerLeaseAfterStartFailure(store, lease)
		return nil, err
	}
	sessionCtx, cancel := context.WithCancel(ctx)
	session := &ResourceRecoveryTaskEventConsumerLeaseSession{
		store: store, ttl: ttl, cancel: cancel, done: make(chan struct{}),
		lost: make(chan error, 1), lease: lease,
	}
	go session.run(sessionCtx, heartbeatInterval)
	return session, nil
}


func releaseResourceRecoveryConsumerLeaseAfterStartFailure(
	store ResourceRecoveryTaskEventConsumerLeaseStore,
	lease ResourceRecoveryTaskEventConsumerLease,
) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = store.Release(ctx, lease)
}

func (s *ResourceRecoveryTaskEventConsumerLeaseSession) run(ctx context.Context, interval time.Duration) {
	defer close(s.done)
	defer close(s.lost)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.mu.RLock()
			current := s.lease
			s.mu.RUnlock()
			renewed, err := s.store.Renew(ctx, current, s.ttl)
			if err != nil {
				// Cancellation is an expected shutdown path, not evidence that
				// another consumer has fenced this lease.
				if ctx.Err() != nil {
					return
				}
				s.mu.Lock()
				s.lostErr = err
				s.mu.Unlock()
				select {
				case s.lost <- err:
				default:
				}
				s.cancel()
				return
			}
			s.mu.Lock()
			s.lease = renewed
			s.mu.Unlock()
		}
	}
}

// Lease returns the most recently renewed lease snapshot.
func (s *ResourceRecoveryTaskEventConsumerLeaseSession) Lease() ResourceRecoveryTaskEventConsumerLease {
	if s == nil {
		return ResourceRecoveryTaskEventConsumerLease{}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.lease
}

// Lost is closed when the session ends. It yields one error if renewal failed.
func (s *ResourceRecoveryTaskEventConsumerLeaseSession) Lost() <-chan error {
	if s == nil {
		ch := make(chan error)
		close(ch)
		return ch
	}
	return s.lost
}

// Done is closed when the heartbeat loop exits.
func (s *ResourceRecoveryTaskEventConsumerLeaseSession) Done() <-chan struct{} {
	if s == nil {
		ch := make(chan struct{})
		close(ch)
		return ch
	}
	return s.done
}

// Close stops heartbeats, waits for the loop, then releases the last lease.
// A lease already lost is not released using its stale fencing token.
func (s *ResourceRecoveryTaskEventConsumerLeaseSession) Close(ctx context.Context) error {
	if s == nil { return nil }
	s.stopOnce.Do(func() {
		s.cancel()
		<-s.done
	})
	s.releaseMu.Lock()
	defer s.releaseMu.Unlock()
	if s.releaseDone { return nil }

	s.mu.RLock()
	lostErr := s.lostErr
	lease := s.lease
	s.mu.RUnlock()
	if lostErr != nil { return lostErr }
	if ctx == nil { return fmt.Errorf("nil consumer lease close context") }
	if err := ctx.Err(); err != nil { return err }
	if err := s.store.Release(ctx, lease); err != nil { return err }
	s.releaseDone = true
	return nil
}
