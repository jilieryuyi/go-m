package runtime

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

// ResourceManager coordinates named resource pools and provides one
// lifecycle boundary for runtime-owned external resources.
type ResourceManager struct {
	mu sync.Mutex
	pools map[string]*ResourcePool
	closed bool
}

// ResourceManagerStats is an aggregate snapshot across all managed pools.
type ResourceManagerStats struct {
	Pools int
	Entries int
	ActiveLeases int
	Creating int
	Releasing int
	FailedCleanup int
	Closed bool
	Leaks int
}

// ResourceLeak identifies a long-held resource lease in a named pool.
type ResourceLeak struct {
	Pool string
	ResourcePoolLeak
}

// NewResourceManager creates an empty manager.
func NewResourceManager() *ResourceManager {
	return &ResourceManager{pools: make(map[string]*ResourcePool)}
}

// Pool returns the named pool, creating it on first use.
func (m *ResourceManager) Pool(name string) (*ResourcePool, error) {
	if m == nil {
		return nil, fmt.Errorf("nil M resource manager")
	}
	if name == "" {
		return nil, fmt.Errorf("resource pool name must not be empty")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, ErrResourcePoolClosed
	}
	pool := m.pools[name]
	if pool == nil {
		pool = NewResourcePool()
		m.pools[name] = pool
	}
	return pool, nil
}

// Acquire obtains a resource from a named pool.
func (m *ResourceManager) Acquire(ctx context.Context, poolName, key string, factory ResourceFactory) (*ResourceLease, any, error) {
	pool, err := m.Pool(poolName)
	if err != nil {
		return nil, nil, err
	}
	return pool.Acquire(ctx, key, factory)
}

// AcquireOwned obtains a resource and records an owner label for diagnostics.
func (m *ResourceManager) AcquireOwned(ctx context.Context, poolName, key, owner string, factory ResourceFactory) (*ResourceLease, any, error) {
	pool, err := m.Pool(poolName)
	if err != nil { return nil, nil, err }
	return pool.AcquireOwned(ctx, key, owner, factory)
}

// Leaks aggregates outstanding resource leases whose age meets minAge.
func (m *ResourceManager) Leaks(minAge time.Duration) []ResourceLeak {
	if m == nil { return nil }
	m.mu.Lock()
	pools := make(map[string]*ResourcePool, len(m.pools))
	for name, pool := range m.pools { pools[name] = pool }
	m.mu.Unlock()
	var leaks []ResourceLeak
	for name, pool := range pools {
		for _, leak := range pool.Leaks(minAge) {
			leaks = append(leaks, ResourceLeak{Pool: name, ResourcePoolLeak: leak})
		}
	}
	sort.Slice(leaks, func(i, j int) bool {
		if leaks[i].Pool == leaks[j].Pool { return leaks[i].Key < leaks[j].Key }
		return leaks[i].Pool < leaks[j].Pool
	})
	return leaks
}

// RetryCleanup retries a failed resource cleanup in a named pool. It
// remains available after manager shutdown so callers can recover resources
// whose final cleanup failed during Close.
func (m *ResourceManager) RetryCleanup(ctx context.Context, poolName, key string) error {
	if m == nil {
		return fmt.Errorf("nil M resource manager")
	}
	if poolName == "" {
		return fmt.Errorf("resource pool name must not be empty")
	}
	m.mu.Lock()
	pool := m.pools[poolName]
	m.mu.Unlock()
	if pool == nil {
		return fmt.Errorf("resource pool %q does not exist", poolName)
	}
	return pool.RetryCleanup(ctx, key)
}

// Stats returns aggregate pool and lease counts.
func (m *ResourceManager) Stats() ResourceManagerStats {
	if m == nil {
		return ResourceManagerStats{}
	}
	m.mu.Lock()
	pools := make([]*ResourcePool, 0, len(m.pools))
	for _, pool := range m.pools {
		pools = append(pools, pool)
	}
	stats := ResourceManagerStats{Pools: len(pools), Closed: m.closed}
	m.mu.Unlock()
	for _, pool := range pools {
		poolStats := pool.Stats()
		stats.Entries += poolStats.Entries
		stats.ActiveLeases += poolStats.ActiveLeases
		stats.Creating += poolStats.Creating
		stats.Releasing += poolStats.Releasing
		stats.FailedCleanup += poolStats.FailedCleanup
		stats.Leaks += len(pool.Leaks(0))
	}
	return stats
}

// Close prevents new pools/acquisitions and closes every managed pool. If a
// pool has active leases or cleanup failures, errors are joined and a later
// Close call retries outstanding cleanup.
func (m *ResourceManager) Close(ctx context.Context) error {
	if m == nil {
		return nil
	}
	if ctx == nil {
		return fmt.Errorf("nil resource manager close context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	m.closed = true
	pools := make([]struct {
		name string
		pool *ResourcePool
	}, 0, len(m.pools))
	for name, pool := range m.pools {
		pools = append(pools, struct {
			name string
			pool *ResourcePool
		}{name: name, pool: pool})
	}
	m.mu.Unlock()

	var failures []error
	for _, item := range pools {
		if err := item.pool.Close(ctx); err != nil {
			failures = append(failures, fmt.Errorf("pool %q: %w", item.name, err))
		}
	}
	return errors.Join(failures...)
}

// AcquireResource acquires a pooled resource and registers its lease with the
// EvaluationSession. Closing the session releases the lease using Close's
// context. A caller may also release the returned lease early; the lease is
// idempotent and the session cleanup then becomes a no-op.
func (s *EvaluationSession) AcquireResource(ctx context.Context, manager *ResourceManager, poolName, key string, factory ResourceFactory) (*ResourceLease, any, error) {
	if s == nil {
		return nil, nil, fmt.Errorf("nil M evaluation session")
	}
	if manager == nil {
		return nil, nil, fmt.Errorf("nil M resource manager")
	}
	lease, value, err := manager.AcquireOwned(ctx, poolName, key, fmt.Sprintf("evaluation-session@%p", s), factory)
	if err != nil {
		return nil, nil, err
	}
	_, unregister, err := s.RegisterCleanupContextResource("resource:"+poolName+"/"+key, func(cleanupCtx context.Context) error {
		return lease.Release(cleanupCtx)
	})
	if err != nil {
		rollbackErr := lease.Release(context.Background())
		if rollbackErr != nil {
			return nil, nil, errors.Join(err, fmt.Errorf("release resource after session registration failure: %w", rollbackErr))
		}
		return nil, nil, err
	}
	_ = unregister // The session owns the registration until its close.
	return lease, value, nil
}
