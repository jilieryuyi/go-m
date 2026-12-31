package runtime

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

// ResourceFactory creates one pooled value and its final cleanup callback.
// The callback is invoked exactly once after the last lease is released.
type ResourceFactory func(context.Context) (value any, cleanup func(context.Context) error, err error)

// ResourcePoolEntryState is the observable lifecycle state of one pooled resource.
type ResourcePoolEntryState string

const (
	ResourcePoolEntryCreating ResourcePoolEntryState = "creating"
	ResourcePoolEntryActive ResourcePoolEntryState = "active"
	ResourcePoolEntryReleasing ResourcePoolEntryState = "releasing"
	ResourcePoolEntryCleanupFailed ResourcePoolEntryState = "cleanup_failed"
	ResourcePoolEntryCleanupRetrying ResourcePoolEntryState = "cleanup_retrying"
	ResourcePoolEntryCleanupPending ResourcePoolEntryState = "cleanup_pending"
	ResourcePoolEntryInvalid ResourcePoolEntryState = "invalid"
)

// ResourcePoolEntryStatus is an immutable point-in-time resource lifecycle snapshot.
type ResourcePoolEntryStatus struct {
	Key string
	State ResourcePoolEntryState
	References int
	LeaseCount int
	HasCleanup bool
	Failure string
	CreatedAt time.Time
}

// ResourcePoolEvent records one resource lifecycle transition.
type ResourcePoolEvent struct {
	Sequence uint64
	Time time.Time
	Key string
	From ResourcePoolEntryState
	To ResourcePoolEntryState
	Error string
}

const defaultResourcePoolEventLimit = 256

// ResourcePoolStats is a point-in-time snapshot of a ResourcePool.
type ResourcePoolStats struct {
	Entries       int
	InvalidEntries int
	ActiveLeases  int
	Creating      int
	Releasing     int
	FailedCleanup int
	Closed        bool
}

type resourceLeaseInfo struct {
	owner string
	acquiredAt time.Time
}

// ResourceLeaseDiagnostic describes one outstanding lease without exposing
// the underlying resource value.
type ResourceLeaseDiagnostic struct {
	Owner string
	AcquiredAt time.Time
	Age time.Duration
}

// ResourcePoolLeak describes a resource whose oldest outstanding lease
// exceeds the requested diagnostic threshold.
type ResourcePoolLeak struct {
	Key string
	ValueType string
	References int
	CreatedAt time.Time
	Age time.Duration
	OldestLeaseAge time.Duration
	Leases []ResourceLeaseDiagnostic
	CleanupFailed bool
}

type resourcePoolEntry struct {
	key      string
	value    any
	cleanup  func(context.Context) error
	refs     int
	creating bool
	releasing bool
	failed   error
	changed  chan struct{}
	createdAt time.Time
	leases map[uint64]resourceLeaseInfo
}

// ResourcePool shares lazily created resources by key. It is safe for
// concurrent use. A failed final cleanup remains addressable for explicit
// retry instead of silently discarding the resource.
type ResourcePool struct {
	// closeGate serializes Close attempts while allowing waiting callers to cancel.
	closeGate chan struct{}
	mu      sync.Mutex
	entries map[string]*resourcePoolEntry
	closed  bool
	nextLeaseID uint64
	eventSeq uint64
	events []ResourcePoolEvent
}

// ResourceLease is one independently releasable reference to a pooled value.
// resourcePoolDetachedCleanupError reports a cleanup failure after the
// resource itself has already been disposed. The error remains observable to
// the caller, but the pool must not retain the completed resource entry.
type resourcePoolDetachedCleanupError struct { err error }

func (e resourcePoolDetachedCleanupError) Error() string { return e.err.Error() }
func (e resourcePoolDetachedCleanupError) Unwrap() error { return e.err }

func detachedResourcePoolCleanupError(err error) error {
	if err == nil { return nil }
	return resourcePoolDetachedCleanupError{err: err}
}

func isDetachedResourcePoolCleanupError(err error) bool {
	// Detachment belongs to this exact pool entry, not to nested dependency errors.
	// errors.As would let a child's marker propagate through errors.Join and
	// incorrectly discard an ancestor that still owns retryable dependencies.
	_, detached := err.(resourcePoolDetachedCleanupError)
	return detached
}

type ResourceLease struct {
	pool    *ResourcePool
	entry   *resourcePoolEntry
	leaseID uint64
	once    sync.Once
	releaseErr error
}

var (
	ErrResourcePoolClosed = fmt.Errorf("M resource pool is closed")
	ErrResourcePoolBusy   = fmt.Errorf("M resource pool has active leases or operations")
	ErrResourcePoolKey    = fmt.Errorf("M resource pool key must not be empty")
)

// NewResourcePool creates an empty resource pool.
func NewResourcePool() *ResourcePool {
	return &ResourcePool{entries: make(map[string]*resourcePoolEntry)}
}

// Acquire returns a lease for key, creating the resource once when necessary.
// Concurrent callers for the same key wait for the in-flight factory rather
// than creating duplicate values. Different keys can be created concurrently.
func (p *ResourcePool) Acquire(ctx context.Context, key string, factory ResourceFactory) (*ResourceLease, any, error) {
	return p.AcquireOwned(ctx, key, "", factory)
}

// AcquireOwned records a diagnostic owner label for the returned lease.
func (p *ResourcePool) AcquireOwned(ctx context.Context, key, owner string, factory ResourceFactory) (*ResourceLease, any, error) {
	if p == nil {
		return nil, nil, fmt.Errorf("nil M resource pool")
	}
	if ctx == nil {
		return nil, nil, fmt.Errorf("nil resource acquisition context")
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if key == "" {
		return nil, nil, ErrResourcePoolKey
	}
	if factory == nil {
		return nil, nil, fmt.Errorf("nil resource factory")
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		p.mu.Lock()
		if p.closed {
			p.mu.Unlock()
			return nil, nil, ErrResourcePoolClosed
		}
		entry, exists := p.entries[key]
		if exists && entry == nil {
			p.mu.Unlock()
			return nil, nil, fmt.Errorf("resource %q has a nil entry", key)
		}
		if entry != nil {
			if entry.key != key {
				p.mu.Unlock()
				return nil, nil, fmt.Errorf("resource map key %q does not match entry key %q", key, entry.key)
			}
			if entry.creating || entry.releasing {
				changed := entry.changed
				p.mu.Unlock()
				select {
				case <-ctx.Done():
					return nil, nil, ctx.Err()
				case <-changed:
					continue
				}
			}
			if entry.failed != nil {
				err := entry.failed
				p.mu.Unlock()
				return nil, nil, fmt.Errorf("resource %q cleanup requires retry: %w", key, err)
			}
			entry.refs++
			lease := p.newLeaseLocked(entry, owner)
			value := entry.value
			p.mu.Unlock()
			return lease, value, nil
		}
		entry = &resourcePoolEntry{key: key, refs: 1, creating: true, changed: make(chan struct{}), createdAt: time.Now(), leases: make(map[uint64]resourceLeaseInfo)}
		p.entries[key] = entry
		p.recordLifecycleEventLocked(key, ResourcePoolEntryInvalid, ResourcePoolEntryCreating, nil)
		p.mu.Unlock()

		value, cleanup, err := callResourceFactory(ctx, factory)
		if err == nil && cleanup == nil {
			err = fmt.Errorf("resource factory returned nil cleanup callback")
		}
		if err == nil && ctx.Err() != nil {
			cancelErr := ctx.Err()
			rollbackErr := callResourceCleanup(resourceRollbackContext(ctx), cleanup)
			p.mu.Lock()
			entry.creating = false
			if rollbackErr != nil {
				entry.value = value
				entry.cleanup = cleanup
				entry.refs = 0
				entry.failed = rollbackErr
				p.recordLifecycleEventLocked(key, ResourcePoolEntryCreating, ResourcePoolEntryCleanupFailed, rollbackErr)
			} else {
				delete(p.entries, key)
				p.recordLifecycleEventLocked(key, ResourcePoolEntryCreating, ResourcePoolEntryInvalid, nil)
			}
			signalResourcePoolEntry(entry)
			p.mu.Unlock()
			if rollbackErr != nil {
				return nil, nil, fmt.Errorf("resource %q creation canceled and rollback failed: %w", key, errors.Join(cancelErr, rollbackErr))
			}
			return nil, nil, cancelErr
		}
		if err != nil && cleanup != nil {
			rollbackErr := callResourceCleanup(resourceRollbackContext(ctx), cleanup)
			if rollbackErr != nil {
				p.mu.Lock()
				entry.creating = false
				entry.value = value
				entry.cleanup = cleanup
				entry.refs = 0
				entry.failed = rollbackErr
				p.recordLifecycleEventLocked(key, ResourcePoolEntryCreating, ResourcePoolEntryCleanupFailed, rollbackErr)
				signalResourcePoolEntry(entry)
				p.mu.Unlock()
				return nil, nil, errors.Join(err, fmt.Errorf("resource %q factory rollback failed: %w", key, rollbackErr))
			}
		}
		p.mu.Lock()
		if err != nil {
			entry.creating = false
			delete(p.entries, key)
			p.recordLifecycleEventLocked(key, ResourcePoolEntryCreating, ResourcePoolEntryInvalid, err)
			signalResourcePoolEntry(entry)
			p.mu.Unlock()
			return nil, nil, err
		}
		if p.closed {
			// Close may have started while the factory was running. Do not
			// publish a new lease into a closed pool; roll the value back.
			p.mu.Unlock()
			rollbackErr := callResourceCleanup(resourceRollbackContext(ctx), cleanup)
			p.mu.Lock()
			entry.creating = false
			if rollbackErr != nil {
				entry.value = value
				entry.cleanup = cleanup
				entry.refs = 0
				entry.failed = rollbackErr
				p.recordLifecycleEventLocked(key, ResourcePoolEntryCreating, ResourcePoolEntryCleanupFailed, rollbackErr)
			} else {
				delete(p.entries, key)
				p.recordLifecycleEventLocked(key, ResourcePoolEntryCreating, ResourcePoolEntryInvalid, nil)
			}
			signalResourcePoolEntry(entry)
			p.mu.Unlock()
			if rollbackErr != nil {
				return nil, nil, errors.Join(ErrResourcePoolClosed, fmt.Errorf("resource %q close-race rollback failed: %w", key, rollbackErr))
			}
			return nil, nil, ErrResourcePoolClosed
		}
		entry.creating = false
		entry.value = value
		entry.cleanup = cleanup
		p.recordLifecycleEventLocked(key, ResourcePoolEntryCreating, ResourcePoolEntryActive, nil)
		signalResourcePoolEntry(entry)
		lease := p.newLeaseLocked(entry, owner)
		p.mu.Unlock()
		return lease, value, nil
	}
}

func callResourceFactory(ctx context.Context, factory ResourceFactory) (value any, cleanup func(context.Context) error, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("resource factory panic: %v", recovered)
		}
	}()
	return factory(ctx)
}

func (p *ResourcePool) recordLifecycleEventLocked(key string, from, to ResourcePoolEntryState, err error) {
	p.eventSeq++
	event := ResourcePoolEvent{Sequence: p.eventSeq, Time: time.Now(), Key: key, From: from, To: to}
	if err != nil {
		event.Error = err.Error()
	}
	p.events = append(p.events, event)
	if len(p.events) > defaultResourcePoolEventLimit {
		copy(p.events, p.events[len(p.events)-defaultResourcePoolEventLimit:])
		p.events = p.events[:defaultResourcePoolEventLimit]
	}
}

// LifecycleEvents returns a detached, chronological snapshot of recent transitions.
func (p *ResourcePool) LifecycleEvents() []ResourcePoolEvent {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	events := make([]ResourcePoolEvent, len(p.events))
	copy(events, p.events)
	return events
}

func signalResourcePoolEntry(entry *resourcePoolEntry) {
	close(entry.changed)
	entry.changed = make(chan struct{})
}

func (p *ResourcePool) newLeaseLocked(entry *resourcePoolEntry, owner string) *ResourceLease {
	p.nextLeaseID++
	id := p.nextLeaseID
	now := time.Now()
	if entry.leases == nil { entry.leases = make(map[uint64]resourceLeaseInfo) }
	entry.leases[id] = resourceLeaseInfo{owner: owner, acquiredAt: now}
	return &ResourceLease{pool: p, entry: entry, leaseID: id}
}


// Value returns the resource value associated with the lease.
func (l *ResourceLease) Value() any {
	if l == nil || l.entry == nil {
		return nil
	}
	return l.entry.value
}

// Release relinquishes this lease. The final lease triggers cleanup. A failed
// cleanup is retained in the pool and can be retried with RetryCleanup.
func (l *ResourceLease) Release(ctx context.Context) error {
	if l == nil || l.pool == nil || l.entry == nil {
		return nil
	}
	if ctx == nil {
		return fmt.Errorf("nil resource release context")
	}
	l.once.Do(func() {
		l.releaseErr = l.pool.releaseEntry(ctx, l.entry, l.leaseID)
	})
	return l.releaseErr
}

func (p *ResourcePool) releaseEntry(ctx context.Context, entry *resourcePoolEntry, leaseID uint64) error {
	p.mu.Lock()
	if p.entries[entry.key] != entry {
		// A stale lease whose entry was removed or replaced is harmless, but
		// an entry still present under another map key is pool corruption.
		for mapKey, current := range p.entries {
			if current == entry && mapKey != entry.key {
				p.mu.Unlock()
				return fmt.Errorf("resource map key %q does not match entry key %q", mapKey, entry.key)
			}
		}
		p.mu.Unlock()
		return nil
	}
	if entry.cleanup == nil && !entry.creating && !entry.releasing && entry.refs > 0 {
		// A missing callback is an invariant failure, not a cleanup panic.
		// Relinquish this lease without invoking user code; once the final
		// lease is gone, retain the entry as failed so an operator can repair
		// the callback and use RetryCleanup.
		failures := resourcePoolEntryValidationFailures(entry.key, entry, p.nextLeaseID)
		if _, exists := entry.leases[leaseID]; exists && entry.refs == len(entry.leases) {
			delete(entry.leases, leaseID)
			entry.refs--
			if entry.refs == 0 {
				entry.failed = fmt.Errorf("resource %q cleanup callback is missing; cleanup retained for repair", entry.key)
				p.recordLifecycleEventLocked(entry.key, ResourcePoolEntryActive, ResourcePoolEntryCleanupFailed, entry.failed)
			}
			signalResourcePoolEntry(entry)
		}
		p.mu.Unlock()
		return errors.Join(failures...)
	}
	if entry.refs <= 0 {
		p.mu.Unlock()
		return nil
	}
	if _, exists := entry.leases[leaseID]; !exists {
		p.mu.Unlock()
		return nil
	}
	delete(entry.leases, leaseID)
	entry.refs--
	if entry.refs > 0 {
		p.mu.Unlock()
		return nil
	}
	entry.releasing = true
	p.recordLifecycleEventLocked(entry.key, ResourcePoolEntryActive, ResourcePoolEntryReleasing, nil)
	signalResourcePoolEntry(entry)
	cleanup := entry.cleanup
	p.mu.Unlock()

	// A canceled release still relinquishes its lease, but must not start
	// user cleanup work. Retain the entry as retryable so a later explicit
	// RetryCleanup can finish disposal with a live context.
	err := ctx.Err()
	if err == nil {
		err = callResourceCleanup(ctx, cleanup)
	}
	ctxErr := ctx.Err()
	p.mu.Lock()
	entry.releasing = false
	if err != nil {
		if isDetachedResourcePoolCleanupError(err) {
			if p.entries[entry.key] == entry { delete(p.entries, entry.key) }
			p.recordLifecycleEventLocked(entry.key, ResourcePoolEntryReleasing, ResourcePoolEntryInvalid, err)
		} else {
			entry.failed = err
			p.recordLifecycleEventLocked(entry.key, ResourcePoolEntryReleasing, ResourcePoolEntryCleanupFailed, err)
		}
	} else if p.entries[entry.key] == entry {
		delete(p.entries, entry.key)
		p.recordLifecycleEventLocked(entry.key, ResourcePoolEntryReleasing, ResourcePoolEntryInvalid, nil)
	}
	signalResourcePoolEntry(entry)
	p.mu.Unlock()
	return errors.Join(err, ctxErr)
}

func callResourceCleanup(ctx context.Context, cleanup func(context.Context) error) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("resource cleanup panic: %v", recovered)
		}
	}()
	return cleanup(ctx)
}

// RetryCleanup retries a failed final cleanup for key. It never retries an
// entry that still has active leases or is already being released.
func (p *ResourcePool) RetryCleanup(ctx context.Context, key string) error {
	return p.retryCleanup(ctx, key, nil)
}

// retryCleanup optionally pins recovery to the exact entry observed by the
// caller. This prevents a stale lease from retrying a replacement at the same key.
func (p *ResourcePool) retryCleanup(ctx context.Context, key string, expected *resourcePoolEntry) error {
	if p == nil {
		return fmt.Errorf("nil M resource pool")
	}
	if ctx == nil {
		return fmt.Errorf("nil resource cleanup context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	var retryTarget *resourcePoolEntry
	var retryTargetWasReleasing bool
	for {
		// A state-change notification and cancellation can become ready at
		// the same time. Recheck cancellation after every wakeup so a
		// canceled waiter never starts a cleanup callback.
		if err := ctx.Err(); err != nil {
			return err
		}
		p.mu.Lock()
		// Recheck while holding the state lock: cancellation may occur after
		// the loop-level check but before this operation acquires the lock.
		if err := ctx.Err(); err != nil {
			p.mu.Unlock()
			return err
		}
		entry, exists := p.entries[key]
		if expected != nil && entry != expected {
			p.mu.Unlock()
			return nil
		}
		if exists && entry == nil {
			p.mu.Unlock()
			return fmt.Errorf("resource %q has a nil entry", key)
		}
		if !exists {
			p.mu.Unlock()
			if retryTargetWasReleasing {
				// The entry being released was removed while this caller waited.
				return nil
			}
			return fmt.Errorf("resource %q is not in a retryable failed state", key)
		}
		if entry.key != key {
			p.mu.Unlock()
			return fmt.Errorf("resource map key %q does not match entry key %q", key, entry.key)
		}
		if retryTarget != nil && entry != retryTarget {
			p.mu.Unlock()
			if retryTargetWasReleasing {
				// The original releasing entry was removed and its key may now
				// belong to a different resource.
				return nil
			}
			return fmt.Errorf("resource %q changed while waiting for creation", key)
		}
		if entry.releasing || entry.creating {
			changed := entry.changed
			if retryTarget == nil {
				retryTarget = entry
				retryTargetWasReleasing = entry.releasing
			}
			p.mu.Unlock()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-changed:
				continue
			}
		}
		if entry.refs != 0 || entry.failed == nil {
			p.mu.Unlock()
			return fmt.Errorf("resource %q is not in a retryable failed state", key)
		}
		if failures := resourcePoolEntryValidationFailures(key, entry, p.nextLeaseID); len(failures) != 0 {
			p.mu.Unlock()
			return errors.Join(failures...)
		}
		entry.releasing = true
		p.recordLifecycleEventLocked(key, ResourcePoolEntryCleanupFailed, ResourcePoolEntryCleanupRetrying, nil)
		signalResourcePoolEntry(entry)
		cleanup := entry.cleanup
		p.mu.Unlock()

		err := callResourceCleanup(ctx, cleanup)
		ctxErr := ctx.Err()
		p.mu.Lock()
		entry.releasing = false
		if err != nil && !isDetachedResourcePoolCleanupError(err) {
			entry.failed = err
			p.recordLifecycleEventLocked(key, ResourcePoolEntryCleanupRetrying, ResourcePoolEntryCleanupFailed, err)
		} else {
			entry.failed = nil
			if p.entries[key] == entry {
				delete(p.entries, key)
				p.recordLifecycleEventLocked(key, ResourcePoolEntryCleanupRetrying, ResourcePoolEntryInvalid, err)
			}
		}
		signalResourcePoolEntry(entry)
		p.mu.Unlock()
		return errors.Join(err, ctxErr)
	}
}

// Leaks returns detached diagnostics for entries with outstanding leases
// whose oldest lease is at least minAge old. A zero or negative threshold
// includes every currently leased entry.
func (p *ResourcePool) Leaks(minAge time.Duration) []ResourcePoolLeak {
	if p == nil { return nil }
	now := time.Now()
	p.mu.Lock()
	defer p.mu.Unlock()
	var leaks []ResourcePoolLeak
	for key, entry := range p.entries {
		if entry == nil || entry.key != key {
			// Corrupt map identity is not a trustworthy lease diagnostic.
			continue
		}
		// A creating entry reserves one reference before a lease is published.
		// It is an in-flight acquisition, not an outstanding lease or leak.
		if entry.refs == 0 || entry.creating || entry.releasing || len(entry.leases) == 0 { continue }
		leak := ResourcePoolLeak{
			Key: entry.key, ValueType: fmt.Sprintf("%T", entry.value),
			References: entry.refs, CreatedAt: entry.createdAt,
			Age: now.Sub(entry.createdAt), CleanupFailed: entry.failed != nil,
		}
		for _, lease := range entry.leases {
			age := now.Sub(lease.acquiredAt)
			if age > leak.OldestLeaseAge { leak.OldestLeaseAge = age }
			leak.Leases = append(leak.Leases, ResourceLeaseDiagnostic{
				Owner: lease.owner, AcquiredAt: lease.acquiredAt, Age: age,
			})
		}
		sort.Slice(leak.Leases, func(i, j int) bool {
			if leak.Leases[i].Owner == leak.Leases[j].Owner {
				return leak.Leases[i].AcquiredAt.Before(leak.Leases[j].AcquiredAt)
			}
			return leak.Leases[i].Owner < leak.Leases[j].Owner
		})
		if leak.OldestLeaseAge >= minAge { leaks = append(leaks, leak) }
	}
	sort.Slice(leaks, func(i, j int) bool { return leaks[i].Key < leaks[j].Key })
	return leaks
}


// Validate checks internal reference and lifecycle invariants without changing
// the pool. It is intended for diagnostics, tests, and shutdown verification.
// resourcePoolEntryValidationFailures returns deterministic per-entry invariant
// failures. The caller must hold p.mu.
func resourcePoolEntryValidationFailures(key string, entry *resourcePoolEntry, nextLeaseID uint64) []error {
	if entry == nil {
		return []error{fmt.Errorf("resource %q has a nil entry", key)}
	}
	var failures []error
	if key == "" || entry.key != key {
		failures = append(failures, fmt.Errorf("resource map key %q does not match entry key %q", key, entry.key))
	}
	if entry.refs < 0 {
		failures = append(failures, fmt.Errorf("resource %q has negative reference count %d", key, entry.refs))
	}
	if entry.creating && entry.releasing {
		failures = append(failures, fmt.Errorf("resource %q is both creating and releasing", key))
	}
	if entry.creating {
		if entry.refs != 1 || len(entry.leases) != 0 {
			failures = append(failures, fmt.Errorf("resource %q has invalid in-flight acquisition state: refs=%d leases=%d", key, entry.refs, len(entry.leases)))
		}
	} else if entry.refs != len(entry.leases) {
		failures = append(failures, fmt.Errorf("resource %q reference count %d does not match lease records %d", key, entry.refs, len(entry.leases)))
	}
	if entry.failed != nil && entry.refs != 0 {
		failures = append(failures, fmt.Errorf("resource %q has failed cleanup with %d active references", key, entry.refs))
	}
	if entry.releasing {
		if entry.refs != 0 || len(entry.leases) != 0 {
			failures = append(failures, fmt.Errorf("resource %q is releasing with active references: refs=%d leases=%d", key, entry.refs, len(entry.leases)))
		}
		if entry.cleanup == nil {
			failures = append(failures, fmt.Errorf("resource %q is releasing without a cleanup callback", key))
		}
	}
	if entry.failed != nil && entry.creating {
		failures = append(failures, fmt.Errorf("resource %q has failed cleanup while still creating", key))
	}
	if !entry.creating && !entry.releasing && entry.failed == nil && entry.refs == 0 && entry.cleanup == nil {
		failures = append(failures, fmt.Errorf("resource %q is retained without leases, cleanup, or an in-flight transition", key))
	}
	if entry.failed != nil && entry.cleanup == nil {
		failures = append(failures, fmt.Errorf("resource %q has failed cleanup but no cleanup callback", key))
	}
	if !entry.creating && entry.refs > 0 && entry.cleanup == nil {
		failures = append(failures, fmt.Errorf("resource %q has active leases but no cleanup callback", key))
	}
	leaseIDs := make([]uint64, 0, len(entry.leases))
	for id := range entry.leases {
		leaseIDs = append(leaseIDs, id)
	}
	sort.Slice(leaseIDs, func(i, j int) bool { return leaseIDs[i] < leaseIDs[j] })
	for _, id := range leaseIDs {
		if id == 0 || id > nextLeaseID {
			failures = append(failures, fmt.Errorf("resource %q has invalid lease id %d", key, id))
		}
	}
	return failures
}

func (p *ResourcePool) Validate() error {
	if p == nil {
		return fmt.Errorf("nil M resource pool")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	keys := make([]string, 0, len(p.entries))
	for key := range p.entries {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var failures []error
	for _, key := range keys {
		failures = append(failures, resourcePoolEntryValidationFailures(key, p.entries[key], p.nextLeaseID)...)
	}
	return errors.Join(failures...)
}

// resourcePoolEntryState classifies a locked entry without mutating it.
func resourcePoolEntryState(entry *resourcePoolEntry) ResourcePoolEntryState {
	if entry == nil || (entry.creating && entry.releasing) {
		return ResourcePoolEntryInvalid
	}
	if entry.creating {
		return ResourcePoolEntryCreating
	}
	if entry.releasing {
		if entry.failed != nil {
			return ResourcePoolEntryCleanupRetrying
		}
		return ResourcePoolEntryReleasing
	}
	if entry.failed != nil {
		return ResourcePoolEntryCleanupFailed
	}
	if entry.refs > 0 {
		return ResourcePoolEntryActive
	}
	if entry.cleanup != nil {
		return ResourcePoolEntryCleanupPending
	}
	return ResourcePoolEntryInvalid
}

// ResourceStatuses returns detached, key-sorted lifecycle snapshots.
// The snapshot is point-in-time: later transitions do not mutate returned values.
func (p *ResourcePool) ResourceStatuses() []ResourcePoolEntryStatus {
	if p == nil { return nil }
	p.mu.Lock()
	defer p.mu.Unlock()
	keys := make([]string, 0, len(p.entries))
	for key := range p.entries { keys = append(keys, key) }
	sort.Strings(keys)
	statuses := make([]ResourcePoolEntryStatus, 0, len(keys))
	for _, key := range keys {
		entry := p.entries[key]
		status := ResourcePoolEntryStatus{Key: key, State: ResourcePoolEntryInvalid}
		if entry != nil {
			status.State = resourcePoolEntryState(entry)
			status.References = entry.refs
			status.LeaseCount = len(entry.leases)
			status.HasCleanup = entry.cleanup != nil
			status.CreatedAt = entry.createdAt
			if entry.failed != nil { status.Failure = entry.failed.Error() }
		}
		if failures := resourcePoolEntryValidationFailures(key, entry, p.nextLeaseID); len(failures) != 0 {
			status.State = ResourcePoolEntryInvalid
			if entry != nil && entry.failed != nil {
				failures = append(failures, fmt.Errorf("cleanup failure: %w", entry.failed))
			}
			status.Failure = errors.Join(failures...).Error()
		}
		statuses = append(statuses, status)
	}
	return statuses
}

// Stats returns aggregate pool state without exposing internal entries.
func (p *ResourcePool) Stats() ResourcePoolStats {
	if p == nil {
		return ResourcePoolStats{}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	stats := ResourcePoolStats{Entries: len(p.entries), Closed: p.closed}
	for key, entry := range p.entries {
		if len(resourcePoolEntryValidationFailures(key, entry, p.nextLeaseID)) != 0 {
			stats.InvalidEntries++
		}
		if entry == nil {
			continue
		}
		stats.ActiveLeases += len(entry.leases)
		if entry.creating { stats.Creating++ }
		if entry.releasing { stats.Releasing++ }
		if entry.failed != nil { stats.FailedCleanup++ }
	}
	return stats
}

// Close prevents future acquisitions and releases all currently idle resources.
// Leased and in-flight entries remain intact; a later Close can finish draining
// them. Concurrent Close attempts are serialized and waiting is context-aware.
// Failed cleanup entries remain retryable.
func (p *ResourcePool) Close(ctx context.Context) error {
	if p == nil {
		return nil
	}
	if ctx == nil {
		return fmt.Errorf("nil resource pool close context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	p.mu.Lock()
	if p.closeGate == nil {
		p.closeGate = make(chan struct{}, 1)
	}
	gate := p.closeGate
	p.mu.Unlock()
	select {
	case gate <- struct{}{}:
		defer func() { <-gate }()
	case <-ctx.Done():
		return ctx.Err()
	}
	// Gate acquisition and cancellation may become ready together. Recheck
	// before changing pool state so a canceled waiter cannot start shutdown.
	if err := ctx.Err(); err != nil {
		return err
	}

	p.mu.Lock()
	// Cancellation may occur after the gate-level check but before the
	// shutdown state transition acquires the pool mutex.
	if err := ctx.Err(); err != nil {
		p.mu.Unlock()
		return err
	}
	p.closed = true
	entries := make([]*resourcePoolEntry, 0, len(p.entries))
	// Track entries skipped because a lease or lifecycle operation was still
	// active. If one of those entries becomes cleanup-failed concurrently,
	// Close must report Busy: that failure was not part of this Close pass.
	// A cleanup failure produced by this pass is already returned directly
	// and must not be mislabeled Busy (which would trigger manager retries).
	skippedEntries := make(map[*resourcePoolEntry]struct{})
	var invalidEntries []error
	for key, entry := range p.entries {
		if entry == nil {
			invalidEntries = append(invalidEntries, fmt.Errorf("resource %q has a nil entry", key))
			continue
		}
		if validationFailures := resourcePoolEntryValidationFailures(key, entry, p.nextLeaseID); len(validationFailures) != 0 {
			// Corrupt entries are diagnostic-only until repaired. In particular,
			// never invoke a missing or otherwise untrusted cleanup callback.
			invalidEntries = append(invalidEntries, validationFailures...)
			continue
		}
		// A pool may contain resources from both sides of a cross-pool
		// dependency. Close every currently idle entry instead of letting
		// one leased entry prevent unrelated cleanup in the same pool.
		if entry.refs != 0 || entry.creating || entry.releasing {
			skippedEntries[entry] = struct{}{}
			continue
		}
		from := resourcePoolEntryState(entry)
		entry.releasing = true
		to := ResourcePoolEntryReleasing
		if entry.failed != nil { to = ResourcePoolEntryCleanupRetrying }
		p.recordLifecycleEventLocked(entry.key, from, to, nil)
		signalResourcePoolEntry(entry)
		entries = append(entries, entry)
	}
	// Map iteration is deliberately unordered. Stable key order makes cleanup
	// callbacks and their externally visible side effects deterministic.
	sort.Slice(entries, func(i, j int) bool { return entries[i].key < entries[j].key })
	sort.Slice(invalidEntries, func(i, j int) bool { return invalidEntries[i].Error() < invalidEntries[j].Error() })
	p.mu.Unlock()

	var failures []error
	for _, err := range invalidEntries {
		failures = append(failures, err)
	}
	for i, entry := range entries {
		if err := ctx.Err(); err != nil {
			// Entries not yet attempted must leave the releasing state so a
			// later Close can retry them. Their previous failure is retained.
			p.mu.Lock()
			for _, pending := range entries[i:] {
				from := ResourcePoolEntryReleasing
				if pending.failed != nil {
					from = ResourcePoolEntryCleanupRetrying
				}
				pending.releasing = false
				to := ResourcePoolEntryCleanupPending
				if pending.failed != nil {
					to = ResourcePoolEntryCleanupFailed
				}
				p.recordLifecycleEventLocked(pending.key, from, to, err)
				signalResourcePoolEntry(pending)
			}
			p.mu.Unlock()
			failures = append(failures, err)
			break
		}
		retrying := entry.failed != nil
		err := callResourceCleanup(ctx, entry.cleanup)
		p.mu.Lock()
		entry.releasing = false
		if err != nil {
			from := ResourcePoolEntryReleasing
			if retrying { from = ResourcePoolEntryCleanupRetrying }
			if isDetachedResourcePoolCleanupError(err) {
				if p.entries[entry.key] == entry { delete(p.entries, entry.key) }
				p.recordLifecycleEventLocked(entry.key, from, ResourcePoolEntryInvalid, err)
			} else {
				entry.failed = err
				p.recordLifecycleEventLocked(entry.key, from, ResourcePoolEntryCleanupFailed, err)
			}
			failures = append(failures, fmt.Errorf("%s: %w", entry.key, err))
		} else if p.entries[entry.key] == entry {
			delete(p.entries, entry.key)
			from := ResourcePoolEntryReleasing
			if retrying { from = ResourcePoolEntryCleanupRetrying }
			p.recordLifecycleEventLocked(entry.key, from, ResourcePoolEntryInvalid, nil)
		}
		signalResourcePoolEntry(entry)
		p.mu.Unlock()
	}

	p.mu.Lock()
	busy := false
	for _, entry := range p.entries {
		if entry == nil {
			busy = true
			continue
		}
		// A concurrent final lease release may fail after this Close pass
		// skipped the still-leased or already-releasing entry. Treat the
		// resulting failed cleanup as unfinished shutdown work, not success.
		if entry.refs != 0 || entry.creating || entry.releasing {
			busy = true
			break
		}
		if entry.failed != nil {
			if _, skipped := skippedEntries[entry]; skipped {
				busy = true
				break
			}
			// Cleanup failures attempted by this Close pass are already
			// present in failures. Returning Busy as well would make callers
			// mistake a completed failed callback for in-flight work.
		}
	}
	p.mu.Unlock()
	if busy && len(failures) == 0 {
		return ErrResourcePoolBusy
	}
	if busy {
		failures = append(failures, ErrResourcePoolBusy)
	}
	if err := ctx.Err(); err != nil {
		failures = append(failures, err)
	}
	if len(failures) != 0 {
		return errors.Join(failures...)
	}
	return nil
}
