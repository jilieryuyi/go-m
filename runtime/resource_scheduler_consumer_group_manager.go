package runtime

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"
)

// ResourceRecoveryTaskEventConsumerGroupManager owns heartbeat sessions for
// consumer groups within one process. Cross-process ownership is delegated to
// the configured lease store.
type ResourceRecoveryTaskEventConsumerGroupManager struct {
	store ResourceRecoveryTaskEventConsumerLeaseStore
	ctx context.Context
	cancel context.CancelFunc
	mu sync.Mutex
	startWG sync.WaitGroup
	sessions map[string]*ResourceRecoveryTaskEventConsumerLeaseSession
	starting map[string]chan struct{}
	closed bool
}

// NewResourceRecoveryTaskEventConsumerGroupManager creates a process-local
// lifecycle manager backed by the supplied lease store.
func NewResourceRecoveryTaskEventConsumerGroupManager(store ResourceRecoveryTaskEventConsumerLeaseStore) (*ResourceRecoveryTaskEventConsumerGroupManager, error) {
	if store == nil {
		return nil, fmt.Errorf("nil consumer lease store")
	}
	managerCtx, cancel := context.WithCancel(context.Background())
	return &ResourceRecoveryTaskEventConsumerGroupManager{
		store: store,
		ctx: managerCtx,
		cancel: cancel,
		sessions: make(map[string]*ResourceRecoveryTaskEventConsumerLeaseSession),
		starting: make(map[string]chan struct{}),
	}, nil
}

// Start waits for group ownership and registers the resulting heartbeat session.
// Concurrent starts for the same group in this manager are serialized.
func (m *ResourceRecoveryTaskEventConsumerGroupManager) Start(
	ctx context.Context,
	groupID, consumerID string,
	ttl, heartbeatInterval, retryInterval time.Duration,
) (*ResourceRecoveryTaskEventConsumerLeaseSession, error) {
	if m == nil {
		return nil, fmt.Errorf("nil consumer group manager")
	}
	if ctx == nil {
		return nil, fmt.Errorf("nil consumer group start context")
	}
	for {
		m.mu.Lock()
		if m.closed {
			m.mu.Unlock()
			return nil, fmt.Errorf("consumer group manager is closed")
		}
		if current := m.sessions[groupID]; current != nil {
			m.mu.Unlock()
			return nil, fmt.Errorf("%w: group %q already managed by this process", ErrResourceRecoveryConsumerLeaseHeld, groupID)
		}
		if wait := m.starting[groupID]; wait != nil {
			m.mu.Unlock()
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-m.ctx.Done():
				return nil, fmt.Errorf("consumer group manager is closed")
			case <-wait:
				continue
			}
		}
		heartbeatInterval, err := normalizeResourceRecoveryConsumerHeartbeat(ttl, heartbeatInterval)
		if err != nil {
			m.mu.Unlock()
			return nil, err
		}
		wait := make(chan struct{})
		m.starting[groupID] = wait
		m.startWG.Add(1)
		m.mu.Unlock()

		startCtx, cancelStart := context.WithCancel(ctx)
		stopManagerCancel := context.AfterFunc(m.ctx, cancelStart)
		lease, err := waitForResourceRecoveryTaskEventConsumerLease(startCtx, m.store, groupID, consumerID, ttl, retryInterval)
		stopManagerCancel()
		cancelStart()

		var session *ResourceRecoveryTaskEventConsumerLeaseSession
		if err == nil {
			session, err = startResourceRecoveryTaskEventConsumerLeaseSessionFromLease(m.ctx, m.store, lease, ttl, heartbeatInterval)
			if err != nil {
				cleanupCtx, cancel := context.WithTimeout(context.Background(), time.Second)
				_ = m.store.Release(cleanupCtx, lease)
				cancel()
			}
		}

		m.mu.Lock()
		delete(m.starting, groupID)
		if err == nil && !m.closed {
			m.sessions[groupID] = session
		}
		close(wait)
		closed := m.closed
		m.mu.Unlock()

		if err != nil {
			m.startWG.Done()
			return nil, err
		}
		if closed {
			cleanupCtx, cancel := context.WithTimeout(context.Background(), time.Second)
			_ = session.Close(cleanupCtx)
			cancel()
			m.startWG.Done()
			return nil, fmt.Errorf("consumer group manager closed during start")
		}
		m.startWG.Done()
		return session, nil
	}
}

// Session returns the managed session for a group, if present.
func (m *ResourceRecoveryTaskEventConsumerGroupManager) Session(groupID string) (*ResourceRecoveryTaskEventConsumerLeaseSession, bool) {
	if m == nil {
		return nil, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	session, ok := m.sessions[groupID]
	return session, ok
}

// Groups returns a stable, sorted snapshot of currently managed group IDs.
func (m *ResourceRecoveryTaskEventConsumerGroupManager) Groups() []string {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	groups := make([]string, 0, len(m.sessions))
	for groupID := range m.sessions {
		groups = append(groups, groupID)
	}
	sort.Strings(groups)
	return groups
}

// Stop stops and releases one managed group session.
func (m *ResourceRecoveryTaskEventConsumerGroupManager) Stop(ctx context.Context, groupID string) error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	session := m.sessions[groupID]
	m.mu.Unlock()
	if session == nil {
		return nil
	}
	if err := session.Close(ctx); err != nil {
		return err
	}
	m.mu.Lock()
	if m.sessions[groupID] == session {
		delete(m.sessions, groupID)
	}
	m.mu.Unlock()
	return nil
}

// Close prevents new starts and stops all currently managed sessions.
// It returns the first release error while attempting every session.
func (m *ResourceRecoveryTaskEventConsumerGroupManager) Close(ctx context.Context) error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	m.closed = true
	m.cancel()
	m.mu.Unlock()

	// Starts already in flight observe manager cancellation and finish cleanup
	// before the final session snapshot is taken.
	m.startWG.Wait()
	m.mu.Lock()
	sessions := make(map[string]*ResourceRecoveryTaskEventConsumerLeaseSession, len(m.sessions))
	for groupID, session := range m.sessions {
		sessions[groupID] = session
	}
	m.mu.Unlock()

	var firstErr error
	for groupID, session := range sessions {
		if err := session.Close(ctx); err != nil && firstErr == nil {
			firstErr = fmt.Errorf("stop consumer group %q: %w", groupID, err)
		}
		m.mu.Lock()
		if m.sessions[groupID] == session {
			delete(m.sessions, groupID)
		}
		m.mu.Unlock()
	}
	return firstErr
}
