package runtime

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

// ResourceManager coordinates named resource pools and provides one
// lifecycle boundary for runtime-owned external resources.
type ResourceManager struct {
	// closeGate serializes shutdown with cleanup-recovery lifecycle passes.
	closeGate chan struct{}
	// closeSerial makes concurrent Close calls wait for one another without
	// changing the fail-fast policy for Close racing a recovery pass.
	closeSerial chan struct{}
	mu sync.Mutex
	pools map[string]*ResourcePool
	dependencies map[resourceNode]map[resourceNode]struct{}
	dependencyDeclared map[resourceNode]bool
	dependencyReservations map[resourceNode]int
	dependencyCommitted map[resourceNode]bool
	closed bool
	audit []ResourceAuditEvent
	auditSeq uint64
	auditLimit int
}

// ResourceManagerStats is an aggregate snapshot across all managed pools.
type ResourceManagerStats struct {
	Pools int
	Entries int
	ActiveLeases int
	Creating int
	Releasing int
	FailedCleanup int
	InvalidEntries int
	Closed bool
	Leaks int
	DependencyEdges int
	AuditEvents int
}

// ResourceDependency describes a resource required by another pooled resource.
// Its factory is used only when the dependency is not already present.
type ResourceDependency struct {
	PoolName string
	Key string
	Owner string
	Factory ResourceFactory
}

// resourceRollbackContext preserves caller values while ensuring rollback cleanup
// is not skipped merely because the acquisition context was canceled.
func resourceRollbackContext(ctx context.Context) context.Context {
	if ctx == nil { return context.Background() }
	return context.WithoutCancel(ctx)
}

var errResourceManagerDependencyCleanup = errors.New("resource manager dependency cleanup failed")

type resourceNode struct {
	pool string
	key string
}

// ResourceGraphNode identifies one named resource in a manager dependency graph.
type ResourceGraphNode struct {
	Pool string
	Key string
}

// ResourceGraphEdge points from a dependent resource to the resource it needs.
type ResourceGraphEdge struct {
	From ResourceGraphNode
	To ResourceGraphNode
}

// ResourceDependencyGraph is a detached, deterministically ordered graph snapshot.
// TopologicalOrder lists dependents before their dependencies, which is also a
// safe cleanup order.
type ResourceDependencyGraph struct {
	Nodes []ResourceGraphNode
	Edges []ResourceGraphEdge
	TopologicalOrder []ResourceGraphNode
}

// ResourceAuditEvent records a lifecycle transition without retaining resource values.
type ResourceAuditEvent struct {
	Sequence uint64
	Time time.Time
	Action string
	Pool string
	Key string
	Owner string
	Error string
}

const defaultResourceAuditLimit = 4096


// ResourceLeak identifies a long-held resource lease in a named pool.
type ResourceLeak struct {
	Pool string
	ResourcePoolLeak
}

// NewResourceManager creates an empty manager.
func NewResourceManager() *ResourceManager {
	return &ResourceManager{pools: make(map[string]*ResourcePool), dependencies: make(map[resourceNode]map[resourceNode]struct{}), dependencyDeclared: make(map[resourceNode]bool), dependencyReservations: make(map[resourceNode]int), dependencyCommitted: make(map[resourceNode]bool), auditLimit: defaultResourceAuditLimit}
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
	lease, value, err := pool.Acquire(ctx, key, factory)
	m.recordAudit("acquire", poolName, key, "", err)
	return lease, value, err
}

// AcquireOwned obtains a resource and records an owner label for diagnostics.
func (m *ResourceManager) AcquireOwned(ctx context.Context, poolName, key, owner string, factory ResourceFactory) (*ResourceLease, any, error) {
	pool, err := m.Pool(poolName)
	if err != nil { m.recordAudit("acquire", poolName, key, owner, err); return nil, nil, err }
	lease, value, acquireErr := pool.AcquireOwned(ctx, key, owner, factory)
	m.recordAudit("acquire", poolName, key, owner, acquireErr)
	return lease, value, acquireErr
}

// AcquireWithDependencies acquires dependencies before the primary resource.
// The primary cleanup runs first; dependencies are then released in reverse
// acquisition order. A provisional graph declaration prevents concurrent
// dependency cycles and is committed only after the primary is acquired.
func (m *ResourceManager) AcquireWithDependencies(ctx context.Context, poolName, key, owner string, dependencies []ResourceDependency, factory ResourceFactory) (*ResourceLease, any, error) {
	if m == nil { return nil, nil, fmt.Errorf("nil M resource manager") }
	if ctx == nil { return nil, nil, fmt.Errorf("nil resource acquisition context") }
	if poolName == "" || key == "" { return nil, nil, fmt.Errorf("primary resource pool and key are required") }
	if factory == nil { return nil, nil, fmt.Errorf("nil primary resource factory") }
	deps := make([]ResourceDependency, 0, len(dependencies))
	seen := make(map[resourceNode]struct{}, len(dependencies))
	for _, dep := range dependencies {
		if dep.PoolName == "" || dep.Key == "" || dep.Factory == nil {
			return nil, nil, fmt.Errorf("each resource dependency requires pool, key, and factory")
		}
		node := resourceNode{pool: dep.PoolName, key: dep.Key}
		if node == (resourceNode{pool: poolName, key: key}) {
			return nil, nil, fmt.Errorf("resource cannot depend on itself")
		}
		if _, exists := seen[node]; exists { continue }
		seen[node] = struct{}{}
		deps = append(deps, dep)
	}
	primaryNode := resourceNode{pool: poolName, key: key}
	if err := m.reserveDependencyEdges(primaryNode, deps); err != nil {
		m.recordAudit("dependency-rejected", poolName, key, owner, err)
		return nil, nil, err
	}
	reservationCommitted := false
	defer func() {
		if !reservationCommitted {
			m.rollbackDependencyReservation(primaryNode)
		}
	}()

	leases := make([]*ResourceLease, 0, len(deps))
	// A lease caches its first Release result. Preserve a genuine dependency
	// cleanup failure for the caller instead of immediately retrying it in the
	// same parent cleanup pass. A later parent retry may then retry the exact
	// retained entry; cancellation after successful cleanup is recognized by
	// observing that the original entry has already disappeared.
	dependencyReleaseAttempted := make([]bool, len(deps))
	releaseDependencies := func(cleanupCtx context.Context) error {
		var failures []error
		for i := len(leases)-1; i >= 0; i-- {
			dep := deps[i]
			m.recordAudit("dependency-release-start", dep.PoolName, dep.Key, dep.Owner, nil)
			if !dependencyReleaseAttempted[i] {
				dependencyReleaseAttempted[i] = true
				if err := leases[i].Release(cleanupCtx); err != nil {
					m.recordAudit("dependency-release-failed", dep.PoolName, dep.Key, dep.Owner, err)
					m.mu.Lock()
					pool := m.pools[dep.PoolName]
					m.mu.Unlock()
					if pool == nil {
						m.recordAudit("dependency-release-recovered", dep.PoolName, dep.Key, dep.Owner, nil)
						continue
					}
					pool.mu.Lock()
					retained := pool.entries[dep.Key] == leases[i].entry
					pool.mu.Unlock()
					if !retained {
						m.recordAudit("dependency-release-recovered", dep.PoolName, dep.Key, dep.Owner, nil)
						continue
					}
					if errors.Is(err, errResourceManagerDependencyCleanup) {
						failures = append(failures, err)
						continue
					}
					// Give this dependency one immediate recovery attempt, but
					// never hide the original failure from the caller. Retaining
					// that failure makes the parent cleanup retryable and prevents
					// a successful retry from silently changing Release semantics.
					retryErr := pool.retryCleanup(cleanupCtx, dep.Key, leases[i].entry)
					m.recordAudit("cleanup-retry", dep.PoolName, dep.Key, dep.Owner, retryErr)
					failures = append(failures, errors.Join(
						errResourceManagerDependencyCleanup,
						fmt.Errorf("dependency %s/%s: %w", dep.PoolName, dep.Key, errors.Join(err, retryErr)),
					))
					continue
				}
				m.recordAudit("dependency-release-finished", dep.PoolName, dep.Key, dep.Owner, nil)
				continue
			}

			m.mu.Lock()
			pool := m.pools[dep.PoolName]
			m.mu.Unlock()
			if pool == nil {
				m.recordAudit("dependency-release-recovered", dep.PoolName, dep.Key, dep.Owner, nil)
				continue
			}
			// A previous retry may have completed this exact dependency while
			// the parent cleanup remained failed. Do not retry a stale lease
			// after its entry has already been removed from the dependency pool.
			pool.mu.Lock()
			retained := pool.entries[dep.Key] == leases[i].entry
			pool.mu.Unlock()
			if !retained {
				m.recordAudit("dependency-release-recovered", dep.PoolName, dep.Key, dep.Owner, nil)
				continue
			}
			retryErr := pool.retryCleanup(cleanupCtx, dep.Key, leases[i].entry)
			m.recordAudit("cleanup-retry", dep.PoolName, dep.Key, dep.Owner, retryErr)
			if retryErr != nil {
				failures = append(failures, errors.Join(
					errResourceManagerDependencyCleanup,
					fmt.Errorf("dependency %s/%s: %w", dep.PoolName, dep.Key, retryErr),
				))
			} else {
				m.recordAudit("dependency-release-recovered", dep.PoolName, dep.Key, dep.Owner, nil)
			}
		}
		return errors.Join(failures...)
	}
	for _, dep := range deps {
		lease, _, err := m.AcquireOwned(ctx, dep.PoolName, dep.Key, dep.Owner, dep.Factory)
		if err != nil {
			rollbackErr := releaseDependencies(resourceRollbackContext(ctx))
			return nil, nil, errors.Join(err, rollbackErr)
		}
		leases = append(leases, lease)
	}

	var transferred atomic.Bool
	wrappedFactory := func(factoryCtx context.Context) (value any, cleanup func(context.Context) error, err error) {
		transferred.Store(true)
		value, underlyingCleanup, factoryErr := callResourceFactory(factoryCtx, factory)
		if factoryErr == nil && underlyingCleanup == nil {
			factoryErr = fmt.Errorf("resource factory returned nil cleanup callback")
		}
		var cleanupMu sync.Mutex
		primaryCleaned := underlyingCleanup == nil
		cleanup = func(cleanupCtx context.Context) error {
			m.recordAudit("cleanup-start", poolName, key, owner, nil)
			cleanupMu.Lock()
			if !primaryCleaned {
				if cleanupErr := callResourceCleanup(cleanupCtx, underlyingCleanup); cleanupErr != nil {
					cleanupMu.Unlock()
					m.recordAudit("cleanup-failed", poolName, key, owner, cleanupErr)
					return cleanupErr
				}
				primaryCleaned = true
			}
			cleanupMu.Unlock()
			dependencyErr := releaseDependencies(cleanupCtx)
			m.recordAudit("cleanup-finished", poolName, key, owner, dependencyErr)
			// A dependency cleanup may finish successfully and cancel the
			// caller's context as its final side effect. The dependency entry is
			// then gone, but this primary must remain retryable so Release still
			// reports cancellation; primaryCleaned prevents repeating its work.
			if dependencyErr == nil {
				if ctxErr := cleanupCtx.Err(); ctxErr != nil {
					return ctxErr
				}
			}
			// A primary whose dependency is shared by another declaration can
			// be detached after its own cleanup; the manager's committed graph
			// remains the retry route for that shared dependency. For an
			// exclusively owned dependency, retain this primary as the retry
			// handle so nested cleanup failures propagate through every ancestor.
			// primaryCleaned prevents repeating a successful primary callback.
			if dependencyErr != nil && m.hasSharedDependency(primaryNode) {
				return detachedResourcePoolCleanupError(dependencyErr)
			}
			return dependencyErr
		}
		return value, cleanup, factoryErr
	}
	lease, value, err := m.AcquireOwned(ctx, poolName, key, owner, wrappedFactory)
	if !transferred.Load() {
		dependencyErr := releaseDependencies(resourceRollbackContext(ctx))
		if err != nil { return nil, nil, errors.Join(err, dependencyErr) }
		if dependencyErr != nil {
			primaryErr := lease.Release(resourceRollbackContext(ctx))
			return nil, nil, errors.Join(dependencyErr, primaryErr)
		}
	}
	if err != nil {
		// ResourcePool retains a failed-cleanup entry when the factory's
		// rollback callback fails. The wrapped primary cleanup still owns the
		// dependency leases, so keep the graph declaration for shutdown order
		// and later cleanup recovery.
		if transferred.Load() && m.primaryCleanupRetained(poolName, key) {
			m.commitDependencyReservation(primaryNode)
			reservationCommitted = true
		}
		return nil, nil, err
	}
	m.commitDependencyReservation(primaryNode)
	reservationCommitted = true
	for _, dep := range deps {
		m.recordAudit("dependency-added", poolName, key, dep.PoolName+"/"+dep.Key, nil)
	}
	return lease, value, nil
}

// primaryCleanupRetained reports whether the pool still owns a failed
// primary entry whose wrapped cleanup retains the dependency leases.
func (m *ResourceManager) primaryCleanupRetained(poolName, key string) bool {
	m.mu.Lock()
	pool := m.pools[poolName]
	m.mu.Unlock()
	if pool == nil {
		return false
	}
	for _, status := range pool.ResourceStatuses() {
		if status.Key == key && status.State == ResourcePoolEntryCleanupFailed {
			return true
		}
	}
	return false
}

// hasSharedDependency reports whether any dependency of primary is also
// declared by another primary. Committed declarations remain in the graph
// after a parent entry is disposed, which is intentional: that graph is the
// recovery route for a dependency shared by multiple parents.
func (m *ResourceManager) hasSharedDependency(primary resourceNode) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for dependency := range m.dependencies[primary] {
		owners := 0
		for _, targets := range m.dependencies {
			if _, ok := targets[dependency]; ok {
				owners++
				if owners > 1 {
					return true
				}
			}
		}
	}
	return false
}

// reserveDependencyEdges publishes a provisional graph declaration before
// acquiring leases. This prevents concurrent opposite declarations from
// deadlocking while ensuring failed acquisitions can roll the declaration back.
func (m *ResourceManager) reserveDependencyEdges(primary resourceNode, deps []ResourceDependency) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrResourcePoolClosed
	}
	requested := make(map[resourceNode]struct{}, len(deps))
	for _, dep := range deps {
		requested[resourceNode{pool: dep.PoolName, key: dep.Key}] = struct{}{}
	}
	if m.dependencyDeclared[primary] {
		existing := m.dependencies[primary]
		if len(existing) != len(requested) {
			return fmt.Errorf("resource %s/%s was already declared with a different dependency set", primary.pool, primary.key)
		}
		for node := range requested {
			if _, ok := existing[node]; !ok {
				return fmt.Errorf("resource %s/%s was already declared with a different dependency set", primary.pool, primary.key)
			}
		}
	} else {
		if m.dependencies == nil {
			m.dependencies = make(map[resourceNode]map[resourceNode]struct{})
		}
		if m.dependencyDeclared == nil {
			m.dependencyDeclared = make(map[resourceNode]bool)
		}
		if m.dependencies[primary] == nil {
			m.dependencies[primary] = make(map[resourceNode]struct{})
		}
		added := make([]resourceNode, 0, len(requested))
		for node := range requested {
			m.dependencies[primary][node] = struct{}{}
			if m.hasDependencyPathLocked(node, primary, make(map[resourceNode]bool)) {
				delete(m.dependencies[primary], node)
				for _, addedNode := range added {
					delete(m.dependencies[primary], addedNode)
				}
				delete(m.dependencies, primary)
				return fmt.Errorf("resource dependency %s/%s -> %s/%s creates a cycle", primary.pool, primary.key, node.pool, node.key)
			}
			added = append(added, node)
		}
		m.dependencyDeclared[primary] = true
	}
	if m.dependencyReservations == nil {
		m.dependencyReservations = make(map[resourceNode]int)
	}
	m.dependencyReservations[primary]++
	return nil
}

// commitDependencyReservation makes a provisional declaration permanent once
// its primary resource has been acquired successfully.
func (m *ResourceManager) commitDependencyReservation(primary resourceNode) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if reservations := m.dependencyReservations[primary]; reservations > 1 {
		m.dependencyReservations[primary] = reservations - 1
	} else {
		// Do not retain a zero-valued reservation. A committed declaration is
		// represented by dependencyCommitted; reservations count only callers
		// that are still in flight.
		delete(m.dependencyReservations, primary)
	}
	if m.dependencyCommitted == nil {
		m.dependencyCommitted = make(map[resourceNode]bool)
	}
	m.dependencyCommitted[primary] = true
}

// rollbackDependencyReservation removes a declaration only after every
// concurrent acquisition using that declaration has failed.
func (m *ResourceManager) rollbackDependencyReservation(primary resourceNode) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if reservations := m.dependencyReservations[primary]; reservations > 1 {
		m.dependencyReservations[primary] = reservations - 1
		return
	}
	delete(m.dependencyReservations, primary)
	if m.dependencyCommitted[primary] {
		return
	}
	delete(m.dependencies, primary)
	delete(m.dependencyDeclared, primary)
}

func (m *ResourceManager) addDependencyEdges(primary resourceNode, deps []ResourceDependency) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed { return ErrResourcePoolClosed }
	if m.dependencies == nil { m.dependencies = make(map[resourceNode]map[resourceNode]struct{}) }
	if m.dependencyDeclared == nil { m.dependencyDeclared = make(map[resourceNode]bool) }
	requested := make(map[resourceNode]struct{}, len(deps))
	for _, dep := range deps { requested[resourceNode{pool:dep.PoolName,key:dep.Key}] = struct{}{} }
	if m.dependencyDeclared[primary] {
		existing := m.dependencies[primary]
		if len(existing) != len(requested) {
			return fmt.Errorf("resource %s/%s was already declared with a different dependency set", primary.pool, primary.key)
		}
		for node := range requested {
			if _, ok := existing[node]; !ok {
				return fmt.Errorf("resource %s/%s was already declared with a different dependency set", primary.pool, primary.key)
			}
		}
		return nil
	}
	added := make([]resourceNode, 0, len(requested))
	if m.dependencies[primary] == nil { m.dependencies[primary] = make(map[resourceNode]struct{}) }
	for node := range requested {
		m.dependencies[primary][node] = struct{}{}
		if m.hasDependencyPathLocked(node, primary, make(map[resourceNode]bool)) {
			delete(m.dependencies[primary], node)
			for _, addedNode := range added { delete(m.dependencies[primary], addedNode) }
			delete(m.dependencies, primary)
			return fmt.Errorf("resource dependency %s/%s -> %s/%s creates a cycle", primary.pool, primary.key, node.pool, node.key)
		}
		added = append(added, node)
	}
	m.dependencyDeclared[primary] = true
	if m.dependencyCommitted == nil {
		m.dependencyCommitted = make(map[resourceNode]bool)
	}
	m.dependencyCommitted[primary] = true
	return nil
}

func (m *ResourceManager) hasDependencyPathLocked(from, target resourceNode, visited map[resourceNode]bool) bool {
	if from == target { return true }
	if visited[from] { return false }
	visited[from] = true
	for next := range m.dependencies[from] {
		if m.hasDependencyPathLocked(next, target, visited) { return true }
	}
	return false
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
		if pool == nil {
			continue
		}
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

// DependencyGraph returns a deterministic, detached dependency graph snapshot.
func (m *ResourceManager) DependencyGraph() ResourceDependencyGraph {
	if m == nil { return ResourceDependencyGraph{} }
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.dependencyGraphLocked()
}

// dependencyGraphLocked builds a detached snapshot while m.mu is held.
func (m *ResourceManager) dependencyGraphLocked() ResourceDependencyGraph {
	nodes := make(map[resourceNode]struct{})
	indegree := make(map[resourceNode]int)
	adjacency := make(map[resourceNode][]resourceNode)
	var graph ResourceDependencyGraph
	for from, targets := range m.dependencies {
		nodes[from] = struct{}{}
		for to := range targets {
			nodes[to] = struct{}{}
			adjacency[from] = append(adjacency[from], to)
			indegree[to]++
			graph.Edges = append(graph.Edges, ResourceGraphEdge{From: ResourceGraphNode{Pool: from.pool, Key: from.key}, To: ResourceGraphNode{Pool: to.pool, Key: to.key}})
		}
	}
	less := func(a, b resourceNode) bool {
		if a.pool == b.pool { return a.key < b.key }
		return a.pool < b.pool
	}
	for node := range nodes { graph.Nodes = append(graph.Nodes, ResourceGraphNode{Pool: node.pool, Key: node.key}) }
	sort.Slice(graph.Nodes, func(i,j int) bool {
		if graph.Nodes[i].Pool == graph.Nodes[j].Pool { return graph.Nodes[i].Key < graph.Nodes[j].Key }
		return graph.Nodes[i].Pool < graph.Nodes[j].Pool
	})
	sort.Slice(graph.Edges, func(i,j int) bool {
		a,b := graph.Edges[i], graph.Edges[j]
		if a.From.Pool != b.From.Pool { return a.From.Pool < b.From.Pool }
		if a.From.Key != b.From.Key { return a.From.Key < b.From.Key }
		if a.To.Pool != b.To.Pool { return a.To.Pool < b.To.Pool }
		return a.To.Key < b.To.Key
	})
	var ready []resourceNode
	for node := range nodes { if indegree[node] == 0 { ready = append(ready,node) } }
	sort.Slice(ready, func(i,j int) bool { return less(ready[i],ready[j]) })
	for len(ready)>0 {
		node := ready[0]; ready = ready[1:]
		graph.TopologicalOrder = append(graph.TopologicalOrder, ResourceGraphNode{Pool:node.pool,Key:node.key})
		for _, next := range adjacency[node] {
			indegree[next]--
			if indegree[next] == 0 {
				ready = append(ready,next)
				sort.Slice(ready,func(i,j int) bool { return less(ready[i],ready[j]) })
			}
		}
	}
	return graph
}

// AuditEvents returns a detached copy of the most recent lifecycle events.
// A positive afterSequence returns only events newer than that sequence.
func (m *ResourceManager) AuditEvents(afterSequence uint64) []ResourceAuditEvent {
	if m == nil { return nil }
	m.mu.Lock()
	defer m.mu.Unlock()
	var events []ResourceAuditEvent
	for _, event := range m.audit {
		if event.Sequence > afterSequence { events = append(events,event) }
	}
	return events
}

func (m *ResourceManager) recordAudit(action,pool,key,owner string,err error) {
	if m == nil { return }
	m.mu.Lock()
	m.recordAuditLocked(action,pool,key,owner,err)
	m.mu.Unlock()
}

func (m *ResourceManager) recordAuditLocked(action,pool,key,owner string,err error) {
	if m.auditLimit <= 0 { m.auditLimit = defaultResourceAuditLimit }
	m.auditSeq++
	event := ResourceAuditEvent{Sequence:m.auditSeq,Time:time.Now().UTC(),Action:action,Pool:pool,Key:key,Owner:owner}
	if err != nil { event.Error = err.Error() }
	if len(m.audit) == m.auditLimit {
		copy(m.audit,m.audit[1:])
		m.audit = m.audit[:len(m.audit)-1]
	}
	m.audit = append(m.audit,event)
}


// Validate checks every managed pool and the dependency graph for internal
// consistency. Pool locks are acquired only after releasing the manager lock,
// avoiding lock-order coupling with lifecycle operations.
func (m *ResourceManager) Validate() error {
	if m == nil { return fmt.Errorf("nil M resource manager") }
	m.mu.Lock()
	poolNames := make([]string, 0, len(m.pools))
	pools := make(map[string]*ResourcePool, len(m.pools))
	for name, pool := range m.pools {
		poolNames = append(poolNames, name)
		pools[name] = pool
	}
	graph := m.dependencyGraphLocked()
	var failures []error
	for from, targets := range m.dependencies {
		if from.pool == "" || from.key == "" {
			failures = append(failures, fmt.Errorf("dependency graph has invalid source node %q/%q", from.pool, from.key))
		}
		if !m.dependencyDeclared[from] {
			failures = append(failures, fmt.Errorf("dependency graph source %q/%q has no declaration marker", from.pool, from.key))
		}
		for to := range targets {
			if to.pool == "" || to.key == "" {
				failures = append(failures, fmt.Errorf("dependency %q/%q points to invalid node %q/%q", from.pool, from.key, to.pool, to.key))
			}
		}
	}
	for node, declared := range m.dependencyDeclared {
		if declared && (node.pool == "" || node.key == "") {
			failures = append(failures, fmt.Errorf("dependency declaration has invalid node %q/%q", node.pool, node.key))
		}
	}
	for node, reservations := range m.dependencyReservations {
		if node.pool == "" || node.key == "" {
			failures = append(failures, fmt.Errorf("dependency reservation has invalid node %q/%q", node.pool, node.key))
		}
		if reservations <= 0 {
			failures = append(failures, fmt.Errorf("dependency reservation for %q/%q has invalid count %d", node.pool, node.key, reservations))
		}
		if !m.dependencyDeclared[node] {
			failures = append(failures, fmt.Errorf("dependency reservation for %q/%q has no declaration", node.pool, node.key))
		}
	}
	for node, committed := range m.dependencyCommitted {
		if committed && !m.dependencyDeclared[node] {
			failures = append(failures, fmt.Errorf("committed dependency declaration %q/%q is missing", node.pool, node.key))
		}
	}
	for node, declared := range m.dependencyDeclared {
		if declared && !m.dependencyCommitted[node] && m.dependencyReservations[node] == 0 {
			failures = append(failures, fmt.Errorf("dependency declaration %q/%q has neither a committed owner nor an in-flight reservation", node.pool, node.key))
		}
	}
	if len(graph.TopologicalOrder) != len(graph.Nodes) {
		failures = append(failures, fmt.Errorf("resource dependency graph contains a cycle: ordered %d of %d nodes", len(graph.TopologicalOrder), len(graph.Nodes)))
	}
	// A reservation owns the entire provisional edge set, including target
	// nodes whose pools have not yet been created by AcquireOwned. Validate
	// must not mistake those in-flight targets for dangling committed nodes.
	reservedNodes := make(map[resourceNode]bool)
	for primary, targets := range m.dependencies {
		if m.dependencyReservations[primary] == 0 {
			continue
		}
		reservedNodes[primary] = true
		for target := range targets {
			reservedNodes[target] = true
		}
	}
	for _, node := range graph.Nodes {
		if pools[node.Pool] == nil && (!reservedNodes[resourceNode{pool: node.Pool, key: node.Key}] ||
			m.dependencyCommitted[resourceNode{pool: node.Pool, key: node.Key}]) {
			failures = append(failures, fmt.Errorf("dependency graph references missing pool %q", node.Pool))
		}
	}
	m.mu.Unlock()
	sort.Strings(poolNames)
	for _, name := range poolNames {
		if pools[name] == nil {
			failures = append(failures, fmt.Errorf("managed pool %q is nil", name))
			continue
		}
		if err := pools[name].Validate(); err != nil {
			failures = append(failures, fmt.Errorf("pool %q: %w", name, err))
		}
	}
	return errors.Join(failures...)
}

// acquireLifecycleGate serializes manager-wide and targeted cleanup recovery
// with Close. Background and targeted retries fail fast; cancellable bulk
// retries may wait and abandon the wait when their context is canceled.
func (m *ResourceManager) acquireLifecycleGate(ctx context.Context, wait bool) (func(), error) {
	if ctx == nil {
		return nil, fmt.Errorf("nil resource lifecycle context")
	}
	m.mu.Lock()
	if m.closeGate == nil {
		m.closeGate = make(chan struct{}, 1)
	}
	gate := m.closeGate
	m.mu.Unlock()
	if wait {
		select {
		case gate <- struct{}{}:
			return func() { <-gate }, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	select {
	case gate <- struct{}{}:
		return func() { <-gate }, nil
	default:
		return nil, ErrResourcePoolBusy
	}
}

// ResourceCleanupRetryResult reports one item processed by a manager-wide recovery pass.
type ResourceCleanupRetryResult struct {
	Pool string
	Key string
	Error string
}

// RetryFailedCleanups retries every resource that is in cleanup_failed state
// when the recovery pass snapshots the manager. Pools and keys are processed
// in deterministic order. A failure for one resource does not stop later retries.
func (m *ResourceManager) RetryFailedCleanups(ctx context.Context) ([]ResourceCleanupRetryResult, error) {
	if m == nil {
		return nil, fmt.Errorf("nil M resource manager")
	}
	if ctx == nil {
		return nil, fmt.Errorf("nil resource cleanup context")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	releaseGate, gateErr := m.acquireLifecycleGate(ctx, ctx.Done() != nil)
	if gateErr != nil {
		if !errors.Is(gateErr, ErrResourcePoolBusy) {
			return nil, gateErr
		}
		// A targeted retry owns the lifecycle gate. Report its in-flight
		// entries explicitly instead of returning an empty bulk result.
		m.mu.Lock()
		names := make([]string, 0, len(m.pools))
		pools := make(map[string]*ResourcePool, len(m.pools))
		for name, pool := range m.pools {
			names = append(names, name)
			pools[name] = pool
		}
		m.mu.Unlock()
		sort.Strings(names)
		var results []ResourceCleanupRetryResult
		failures := []error{gateErr}
		for _, name := range names {
			pool := pools[name]
			if pool == nil {
				continue
			}
			pool.mu.Lock()
			keys := make([]string, 0)
			for key, entry := range pool.entries {
				if entry != nil && (entry.creating || entry.releasing) {
					keys = append(keys, key)
				}
			}
			pool.mu.Unlock()
			sort.Strings(keys)
			for _, key := range keys {
				busyErr := fmt.Errorf("resource %s/%s: %w", name, key, ErrResourcePoolBusy)
				results = append(results, ResourceCleanupRetryResult{Pool: name, Key: key, Error: busyErr.Error()})
				failures = append(failures, busyErr)
				m.recordAudit("cleanup-retry", name, key, "manager-recovery", busyErr)
			}
		}
		return results, errors.Join(failures...)
	}
	defer releaseGate()
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	m.mu.Lock()
	names := make([]string, 0, len(m.pools))
	pools := make(map[string]*ResourcePool, len(m.pools))
	for name, pool := range m.pools {
		names = append(names, name)
		pools[name] = pool
	}
	m.mu.Unlock()
	sort.Strings(names)

	var results []ResourceCleanupRetryResult
	var failures []error
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			failures = append(failures, err)
			break
		}
		pool := pools[name]
		if pool == nil {
			err := fmt.Errorf("resource pool %q is nil", name)
			results = append(results, ResourceCleanupRetryResult{Pool: name, Error: err.Error()})
			failures = append(failures, err)
			m.recordAudit("cleanup-retry", name, "", "manager-recovery", err)
			continue
		}
		type cleanupSnapshot struct {
			key   string
			entry *resourcePoolEntry
			err   error
		}
		pool.mu.Lock()
		snapshots := make([]cleanupSnapshot, 0, len(pool.entries))
		for key, entry := range pool.entries {
			switch {
			case entry == nil:
				snapshots = append(snapshots, cleanupSnapshot{key: key, err: fmt.Errorf("resource %q has a nil entry", key)})
			case entry.key != key:
				snapshots = append(snapshots, cleanupSnapshot{key: key, entry: entry, err: fmt.Errorf("resource map key %q does not match entry key %q", key, entry.key)})
			case entry.failed != nil && !entry.creating && !entry.releasing:
				snapshots = append(snapshots, cleanupSnapshot{key: key, entry: entry})
			}
		}
		pool.mu.Unlock()
		sort.Slice(snapshots, func(i, j int) bool { return snapshots[i].key < snapshots[j].key })

		for _, snapshot := range snapshots {
			result := ResourceCleanupRetryResult{Pool: name, Key: snapshot.key}
			err := snapshot.err
			if err != nil {
				err = resourceRecoverySnapshotError(pool, snapshot.key, snapshot.entry)
			} else {
				err = retryCleanupFromSnapshot(ctx, pool, snapshot.key, snapshot.entry)
			}
			if err != nil {
				result.Error = err.Error()
				failures = append(failures, fmt.Errorf("resource %s/%s: %w", name, snapshot.key, err))
			}
			results = append(results, result)
			m.recordAudit("cleanup-retry", name, snapshot.key, "manager-recovery", err)
			if ctx.Err() != nil {
				failures = append(failures, ctx.Err())
				break
			}
		}
		if ctx.Err() != nil {
			break
		}
	}
	return results, errors.Join(failures...)
}

// retryCleanupFromSnapshot pins recovery to the exact entry captured in the
// manager's failed-cleanup snapshot. A reused key is never allowed to redirect
// an old recovery attempt to a replacement resource.
func retryCleanupFromSnapshot(ctx context.Context, pool *ResourcePool, key string, expected *resourcePoolEntry) error {
	return pool.retryCleanup(ctx, key, expected)
}

// resourceRecoverySnapshotError revalidates a corrupt snapshot before reporting
// it. A concurrent repair or replacement makes the snapshot stale, not a
// current recovery failure.
func resourceRecoverySnapshotError(pool *ResourcePool, key string, expected *resourcePoolEntry) error {
	if pool == nil {
		return fmt.Errorf("nil M resource pool")
	}
	pool.mu.Lock()
	defer pool.mu.Unlock()
	entry, exists := pool.entries[key]
	if !exists || entry != expected {
		return nil
	}
	if entry == nil {
		return fmt.Errorf("resource %q has a nil entry", key)
	}
	if entry.key != key {
		return fmt.Errorf("resource map key %q does not match entry key %q", key, entry.key)
	}
	return nil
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
	if ctx == nil {
		return fmt.Errorf("nil resource cleanup context")
	}
	releaseGate, gateErr := m.acquireLifecycleGate(ctx, false)
	if gateErr != nil {
		return gateErr
	}
	defer releaseGate()
	m.mu.Lock()
	pool := m.pools[poolName]
	m.mu.Unlock()
	if pool == nil {
		return fmt.Errorf("resource pool %q does not exist", poolName)
	}
	primaryNode := resourceNode{pool: poolName, key: key}
	var dependencies []resourceNode
	m.mu.Lock()
	for dependency := range m.dependencies[primaryNode] {
		dependencies = append(dependencies, dependency)
	}
	m.mu.Unlock()
	sort.Slice(dependencies, func(i, j int) bool {
		if dependencies[i].pool == dependencies[j].pool {
			return dependencies[i].key < dependencies[j].key
		}
		return dependencies[i].pool < dependencies[j].pool
	})
	// Prefer the primary retry handle when it still exists. A detached
	// primary whose cleanup completed must not be recreated merely to retry
	// a dependency; use its retained graph edges instead.
	primaryExists := false
	for _, status := range pool.ResourceStatuses() {
		if status.Key == key {
			primaryExists = true
			break
		}
	}
	if primaryExists {
		err := pool.RetryCleanup(ctx, key)
		m.recordAudit("cleanup-retry", poolName, key, "", err)
		return err
	}
	if len(dependencies) == 0 {
		err := pool.RetryCleanup(ctx, key)
		m.recordAudit("cleanup-retry", poolName, key, "", err)
		return err
	}
	var failures []error
	for _, dependency := range dependencies {
		m.mu.Lock()
		dependencyPool := m.pools[dependency.pool]
		m.mu.Unlock()
		if dependencyPool == nil {
			failures = append(failures, fmt.Errorf("dependency pool %q does not exist", dependency.pool))
			continue
		}
		dependencyExists := false
		for _, status := range dependencyPool.ResourceStatuses() {
			if status.Key == dependency.key {
				dependencyExists = true
				break
			}
		}
		if !dependencyExists {
			continue
		}
		if retryErr := dependencyPool.RetryCleanup(ctx, dependency.key); retryErr != nil {
			failures = append(failures, fmt.Errorf("dependency %s/%s: %w", dependency.pool, dependency.key, retryErr))
		}
	}
	err := errors.Join(failures...)
	m.recordAudit("cleanup-retry", poolName, key, "", err)
	return err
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
	stats := ResourceManagerStats{Pools: len(pools), Closed: m.closed, AuditEvents: len(m.audit)}
	for _, edges := range m.dependencies { stats.DependencyEdges += len(edges) }
	m.mu.Unlock()
	for _, pool := range pools {
		if pool == nil {
			continue
		}
		poolStats := pool.Stats()
		stats.Entries += poolStats.Entries
		stats.ActiveLeases += poolStats.ActiveLeases
		stats.Creating += poolStats.Creating
		stats.Releasing += poolStats.Releasing
		stats.FailedCleanup += poolStats.FailedCleanup
		stats.InvalidEntries += poolStats.InvalidEntries
		stats.Leaks += len(pool.Leaks(0))
	}
	// Pool statistics are collected without m.mu to avoid holding the manager
	// lock while acquiring pool locks. Refresh lifecycle state afterwards so
	// a slow pool snapshot cannot return a stale Closed value after Close has
	// already published the shutdown transition.
	m.mu.Lock()
	stats.Closed = m.closed
	m.mu.Unlock()
	return stats
}

// poolCloseOrderLocked returns pools in dependency-aware, deterministic order.
// Callers must hold m.mu. Resource edges point from dependents to dependencies,
// so the graph's topological order is also the desired cleanup order.
func (m *ResourceManager) poolCloseOrderLocked() []string {
	seen := make(map[string]bool, len(m.pools))
	order := make([]string, 0, len(m.pools))
	graph := m.dependencyGraphLocked()
	for _, node := range graph.TopologicalOrder {
		if _, exists := m.pools[node.Pool]; exists && !seen[node.Pool] {
			seen[node.Pool] = true
			order = append(order, node.Pool)
		}
	}
	remaining := make([]string, 0, len(m.pools)-len(order))
	for name := range m.pools {
		if !seen[name] { remaining = append(remaining, name) }
	}
	sort.Strings(remaining)
	return append(order, remaining...)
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
	// Serialize Close calls independently from recovery. This lets a second
	// Close wait for the first shutdown pass, while a background Close still
	// fails fast if a targeted/bulk recovery owns the lifecycle gate.
	m.mu.Lock()
	if m.closeSerial == nil {
		m.closeSerial = make(chan struct{}, 1)
	}
	closeSerial := m.closeSerial
	m.mu.Unlock()
	if ctx.Done() != nil {
		select {
		case closeSerial <- struct{}{}:
			defer func() { <-closeSerial }()
		case <-ctx.Done():
			return ctx.Err()
		}
	} else {
		closeSerial <- struct{}{}
		defer func() { <-closeSerial }()
	}

	releaseLifecycle, err := m.acquireLifecycleGate(ctx, ctx.Done() != nil)
	if err != nil {
		if !errors.Is(err, ErrResourcePoolBusy) {
			return err
		}
		// Preserve the shutdown publication behavior when a background Close
		// races a recovery pass: reject overlapping cleanup, but still prevent
		// new acquisitions and report any pool operations already in flight.
		m.mu.Lock()
		m.closed = true
		m.recordAuditLocked("manager-close", "", "", "", nil)
		order := m.poolCloseOrderLocked()
		pools := make([]struct {
			name string
			pool *ResourcePool
		}, 0, len(order))
		for _, name := range order {
			if pool := m.pools[name]; pool != nil {
				pools = append(pools, struct {
					name string
					pool *ResourcePool
				}{name: name, pool: pool})
			}
		}
		m.mu.Unlock()

		var busyFailures []error
		for _, item := range pools {
			stats := item.pool.Stats()
			if stats.Releasing == 0 && stats.Creating == 0 {
				continue
			}
			poolErr := fmt.Errorf("pool %q: %w", item.name, ErrResourcePoolBusy)
			m.recordAudit("pool-close-failed", item.name, "", "", poolErr)
			busyFailures = append(busyFailures, poolErr)
		}
		if len(busyFailures) == 0 {
			return ErrResourcePoolBusy
		}
		return errors.Join(busyFailures...)
	}
	defer releaseLifecycle()
	// Cancellation can race with acquiring the gate. Recheck before changing
	// manager state so a canceled waiter cannot start a shutdown pass.
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	// Cancellation may occur after the gate-level check but before the
	// shutdown state transition acquires the manager mutex.
	if err := ctx.Err(); err != nil {
		m.mu.Unlock()
		return err
	}
	m.closed = true
	m.recordAuditLocked("manager-close", "", "", "", nil)
	poolOrder := m.poolCloseOrderLocked()
	pools := make([]struct {
		name string
		pool *ResourcePool
	}, 0, len(m.pools))
	nilPoolNames := make([]string, 0)
	for _, name := range poolOrder {
		if pool := m.pools[name]; pool != nil {
			pools = append(pools, struct {
				name string
				pool *ResourcePool
			}{name: name, pool: pool})
		} else {
			nilPoolNames = append(nilPoolNames, name)
		}
	}
	m.mu.Unlock()

	pending := pools
	latestFailures := make(map[string]error)
	for _, name := range nilPoolNames {
		latestFailures[name] = fmt.Errorf("resource pool %q is nil", name)
		m.recordAudit("pool-close-failed", name, "", "", latestFailures[name])
	}
	for len(pending) > 0 {
		// A cleanup callback may release a lease owned by a pool that was
		// already visited in this pass. Snapshot every pending pool so that
		// cross-pool progress is visible before deciding whether to retry.
		passStats := make(map[*ResourcePool]ResourcePoolStats, len(pending))
		for _, item := range pending {
			passStats[item.pool] = item.pool.Stats()
		}
		var next []struct {
			name string
			pool *ResourcePool
		}
		for _, item := range pending {
			m.recordAudit("pool-close-start", item.name, "", "", nil)
			err := item.pool.Close(ctx)
			if err == nil {
				delete(latestFailures, item.name)
				m.recordAudit("pool-close-finished", item.name, "", "", nil)
				continue
			}
			latestFailures[item.name] = err
			m.recordAudit("pool-close-failed", item.name, "", "", err)
			if ctx.Err() != nil {
				// Preserve failures from pools visited earlier in this shutdown
				// pass. Returning only the current pool error would hide cleanup
				// failures that occurred before cancellation was observed.
				latestFailures[item.name] = errors.Join(err, ctx.Err())
				var failures []error
				for _, failedPoolName := range poolOrder {
					if failure := latestFailures[failedPoolName]; failure != nil {
						failures = append(failures, fmt.Errorf("pool %q: %w", failedPoolName, failure))
					}
				}
				return errors.Join(failures...)
			}
			// Retry pools that were busy: another pool may release a lease
			// or finish an in-flight operation that blocked this pool. A
			// cleanup-only failure remains retryable for the caller's next
			// Close pass and must not be invoked repeatedly in this pass.
			// A dependent pool can retain a failed cleanup because releasing
			// one of its dependency leases failed. A later pool in this same
			// shutdown pass may successfully finish that dependency cleanup;
			// retry the dependent pool after observing that cross-pool progress.
			if errors.Is(err, ErrResourcePoolBusy) || errors.Is(err, errResourceManagerDependencyCleanup) {
				next = append(next, item)
			}
		}
		progress := false
		for pool, before := range passStats {
			after := pool.Stats()
			if after.Entries < before.Entries || after.ActiveLeases < before.ActiveLeases ||
				after.Creating < before.Creating || after.Releasing < before.Releasing {
				progress = true
				break
			}
		}
		if len(next) == 0 || !progress {
			break
		}
		pending = next
	}
	// A dependency acquisition may still be inside its primary factory after
	// shutdown closes the pools. Its provisional reservation and Creating
	// entry prove that any dependency leases reported busy by this pass are
	// owned by work that will observe the closed primary pool and roll back.
	// Do not report that expected, self-draining shutdown race as a Close
	// failure; unrelated active leases and cleanup failures remain errors.
	pendingDependencyPools := make(map[string]bool)
	pendingPrimaryPools := make(map[string]bool)
	m.mu.Lock()
	for primary, reservations := range m.dependencyReservations {
		if reservations == 0 {
			continue
		}
		pendingPrimaryPools[primary.pool] = true
		pendingDependencyPools[primary.pool] = true
		for dependency := range m.dependencies[primary] {
			pendingDependencyPools[dependency.pool] = true
		}
	}
	m.mu.Unlock()
	hasCreatingPrimary := false
	for _, item := range pools {
		if pendingPrimaryPools[item.name] && item.pool.Stats().Creating > 0 {
			hasCreatingPrimary = true
			break
		}
	}
	allFailuresArePendingDependencyBusy := true
	for _, name := range poolOrder {
		if err := latestFailures[name]; err != nil &&
			(!errors.Is(err, ErrResourcePoolBusy) || !pendingDependencyPools[name]) {
			allFailuresArePendingDependencyBusy = false
			break
		}
	}
	if hasCreatingPrimary && allFailuresArePendingDependencyBusy {
		return nil
	}

	var failures []error
	for _, name := range poolOrder {
		if err := latestFailures[name]; err != nil {
			failures = append(failures, fmt.Errorf("pool %q: %w", name, err))
		}
	}
	return errors.Join(failures...)
}

// AcquireResourceWithDependencies binds a dependency-managed resource lease
// to this session's cleanup lifecycle.
func (s *EvaluationSession) AcquireResourceWithDependencies(ctx context.Context, manager *ResourceManager, poolName, key string, dependencies []ResourceDependency, factory ResourceFactory) (*ResourceLease, any, error) {
	if s == nil { return nil, nil, fmt.Errorf("nil M evaluation session") }
	if manager == nil { return nil, nil, fmt.Errorf("nil M resource manager") }
	owner := fmt.Sprintf("evaluation-session@%p", s)
	lease, value, err := manager.AcquireWithDependencies(ctx, poolName, key, owner, dependencies, factory)
	if err != nil { return nil, nil, err }
	_, _, err = s.RegisterCleanupContextResource("resource:"+poolName+"/"+key, func(cleanupCtx context.Context) error {
		return lease.Release(cleanupCtx)
	})
	if err != nil {
		rollbackErr := lease.Release(resourceRollbackContext(ctx))
		return nil, nil, errors.Join(err, rollbackErr)
	}
	return lease, value, nil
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
		rollbackErr := lease.Release(resourceRollbackContext(ctx))
		if rollbackErr != nil {
			return nil, nil, errors.Join(err, fmt.Errorf("release resource after session registration failure: %w", rollbackErr))
		}
		return nil, nil, err
	}
	_ = unregister // The session owns the registration until its close.
	return lease, value, nil
}
