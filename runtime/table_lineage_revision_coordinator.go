package runtime

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
)

func isNilTableLineageRevisionWriter(cache TableLineageResultCacheRevisionWriter) bool {
	if cache == nil {
		return true
	}
	value := reflect.ValueOf(cache)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}

var ErrTableLineageRevisionClosed = errors.New("lineage revision is closed")
var ErrTableLineageRevisionCheckpointStale = errors.New("lineage revision checkpoint is stale")
var ErrTableLineageRevisionCheckpointNotResumable = errors.New("lineage revision checkpoint is not resumable")


// TableLineageRevisionCoordinator owns the lifecycle of concurrent lineage
// evaluations. Starting a revision cancels the previous evaluation for the
// same execution context and advances the cache's generation fence.
type TableLineageRevisionCoordinator struct {
	mu     sync.Mutex
	cache  TableLineageResultCacheRevisionWriter
	active map[string]*TableLineageRevision
}

// TableLineageRevision is a cancellation-aware capability to publish or
// invalidate cache entries for one execution generation.
type TableLineageRevision struct {
	mu               sync.Mutex
	executionContext string
	generation       uint64
	ctx              context.Context
	cancel           context.CancelFunc
	cache            TableLineageResultCacheRevisionWriter
	coordinator      *TableLineageRevisionCoordinator
	closed           bool
	terminalState    TableLineageRevisionCheckpointState
}

// NewTableLineageRevisionCoordinator creates a coordinator over a cache that
// supports generation-fenced publication and cleanup.
func NewTableLineageRevisionCoordinator(cache TableLineageResultCacheRevisionWriter) (*TableLineageRevisionCoordinator, error) {
	if isNilTableLineageRevisionWriter(cache) {
		return nil, fmt.Errorf("lineage revision cache must not be nil")
	}
	return &TableLineageRevisionCoordinator{
		cache:  cache,
		active: make(map[string]*TableLineageRevision),
	}, nil
}

// Begin starts a new revision. The previous revision for this execution
// context is cancelled before the new revision becomes active. The cache
// generation is advanced while the coordinator lock is held, so concurrent
// Begin calls have a single, well-defined order.
func (c *TableLineageRevisionCoordinator) Begin(parent context.Context, executionContext string) (*TableLineageRevision, error) {
	if c == nil || isNilTableLineageRevisionWriter(c.cache) {
		return nil, fmt.Errorf("lineage revision coordinator must not be nil")
	}
	if parent == nil {
		return nil, fmt.Errorf("parent context must not be nil")
	}
	if executionContext == "" {
		return nil, fmt.Errorf("execution context must not be empty")
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	generation, err := c.cache.BeginRevision(executionContext)
	if err != nil {
		return nil, fmt.Errorf("begin lineage revision: %w", err)
	}
	ctx, cancel := context.WithCancel(parent)
	revision := &TableLineageRevision{
		executionContext: executionContext,
		generation:       generation,
		ctx:              ctx,
		cancel:           cancel,
		cache:            c.cache,
		coordinator:      c,
	}
	if previous := c.active[executionContext]; previous != nil {
		previous.cancelRevision()
	}
	c.active[executionContext] = revision
	return revision, nil
}

// Resume adopts an existing generation only when the cache confirms that
// the checkpoint still names its current revision. It never increments the
// generation, so recovery cannot silently turn a stale checkpoint into a
// current revision. Only running/prepared checkpoints are resumable.
func (c *TableLineageRevisionCoordinator) Resume(parent context.Context, checkpoint TableLineageRevisionCheckpoint) (*TableLineageRevision, error) {
	if c == nil || isNilTableLineageRevisionWriter(c.cache) {
		return nil, fmt.Errorf("lineage revision coordinator must not be nil")
	}
	if parent == nil {
		return nil, fmt.Errorf("parent context must not be nil")
	}
	if err := parent.Err(); err != nil {
		return nil, err
	}
	if err := validateTableLineageRevisionCheckpoint(checkpoint); err != nil {
		return nil, err
	}
	if checkpoint.State != TableLineageRevisionCheckpointRunning && checkpoint.State != TableLineageRevisionCheckpointPrepared {
		return nil, ErrTableLineageRevisionCheckpointNotResumable
	}
	reader, ok := c.cache.(TableLineageResultCacheRevisionGenerationReader)
	if !ok {
		return nil, fmt.Errorf("lineage result cache does not support checkpoint generation validation")
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	generation, exists := reader.CurrentRevisionGeneration(checkpoint.ExecutionContext)
	if !exists || generation != checkpoint.Generation {
		return nil, ErrTableLineageRevisionCheckpointStale
	}
	if active := c.active[checkpoint.ExecutionContext]; active != nil {
		if active.generation != checkpoint.Generation {
			return nil, fmt.Errorf("execution context %q already has active generation %d", checkpoint.ExecutionContext, active.generation)
		}
		if !active.closed && active.ctx.Err() == nil {
			return active, nil
		}
		// A parent context may have been cancelled without an explicit
		// coordinator cancellation. Retire that dead slot before adoption.
		active.mu.Lock()
		active.cancel()
		active.terminalState = TableLineageRevisionCheckpointCancelled
		active.mu.Unlock()
		delete(c.active, checkpoint.ExecutionContext)
	}
	ctx, cancel := context.WithCancel(parent)
	revision := &TableLineageRevision{
		executionContext: checkpoint.ExecutionContext,
		generation:       checkpoint.Generation,
		ctx:              ctx,
		cancel:           cancel,
		cache:            c.cache,
		coordinator:      c,
	}
	c.active[checkpoint.ExecutionContext] = revision
	return revision, nil
}

// Context returns the context that becomes cancelled when this revision is
// superseded, explicitly cancelled, or its parent is cancelled.
func (r *TableLineageRevision) Context() context.Context {
	if r == nil || r.ctx == nil {
		return context.Background()
	}
	return r.ctx
}

// Generation returns this revision's immutable cache generation.
func (r *TableLineageRevision) Generation() uint64 {
	if r == nil {
		return 0
	}
	return r.generation
}

// ExecutionContext returns the immutable execution-context identifier.
func (r *TableLineageRevision) ExecutionContext() string {
	if r == nil {
		return ""
	}
	return r.executionContext
}

// Publish atomically publishes a batch if this revision has not been
// cancelled or superseded. Explicit revision cancellation is serialized by
// the revision mutex; parent-context cancellation is checked immediately
// before cache access and may race with an operation already in progress.
// The cache generation fence also protects against a newer revision started
// by another coordinator sharing the cache.
func (r *TableLineageRevision) Publish(entries []TableLineageCacheEntry) error {
	if r == nil {
		return fmt.Errorf("lineage revision must not be nil")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return ErrTableLineageRevisionClosed
	}
	if err := r.ctx.Err(); err != nil {
		return err
	}
	if err := r.cache.SetManyForRevision(r.executionContext, r.generation, entries); err != nil {
		return err
	}
	return nil
}

// Cleanup removes obsolete keys only while this revision remains active.
// Parent-context cancellation is checked at the operation boundary; if it
// races after that check, the cache operation may complete.
func (r *TableLineageRevision) Cleanup(keys []string, reason string) (TableLineageCacheInvalidation, error) {
	result := TableLineageCacheInvalidation{Reason: reason, Requested: len(keys)}
	if r == nil {
		return result, fmt.Errorf("lineage revision must not be nil")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return result, ErrTableLineageRevisionClosed
	}
	if err := r.ctx.Err(); err != nil {
		return result, err
	}
	return r.cache.DeleteManyForRevision(r.executionContext, r.generation, keys, reason)
}

// Cancel prevents subsequent publication and cleanup through this revision.
// It is safe to call repeatedly and concurrently with either operation.
func (r *TableLineageRevision) Cancel() {
	if r == nil || r.coordinator == nil {
		return
	}
	r.coordinator.cancelRevision(r)
}

// Cancel cancels and releases the currently active revision for an execution
// context. It returns false when no revision is active.
func (c *TableLineageRevisionCoordinator) Cancel(executionContext string) bool {
	if c == nil || executionContext == "" {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	revision := c.active[executionContext]
	if revision == nil {
		return false
	}
	revision.mu.Lock()
	revision.cancel()
	revision.terminalState = TableLineageRevisionCheckpointCancelled
	revision.mu.Unlock()
	delete(c.active, executionContext)
	return true
}

func (c *TableLineageRevisionCoordinator) cancelRevision(revision *TableLineageRevision) bool {
	if c == nil || revision == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	revision.mu.Lock()
	defer revision.mu.Unlock()
	if revision.closed {
		return false
	}
	revision.cancel()
	revision.terminalState = TableLineageRevisionCheckpointCancelled
	// The revision is always cancelled, but the return value reports whether it
	// still owned the execution-context slot. A superseded revision has already
	// been cancelled by its successor, so it must not look like an active cancel.
	active := c.active[revision.executionContext] == revision
	if active {
		delete(c.active, revision.executionContext)
	}
	return active
}

func (r *TableLineageRevision) cancelRevision() {
	r.mu.Lock()
	r.cancel()
	r.terminalState = TableLineageRevisionCheckpointCancelled
	r.mu.Unlock()
}



// Commit publishes the complete result batch and removes obsolete keys as one
// generation-fenced cache transaction. Parent-context cancellation is checked
// immediately before entering the transaction; cancellation racing after that
// check does not roll back a transaction already in progress. On success the revision is finished
// and its coordinator slot is released. Caches that do not implement the
// transactional extension are rejected without changing cache state.
func (r *TableLineageRevision) Commit(entries []TableLineageCacheEntry, obsoleteKeys []string, reason string) (TableLineageCacheInvalidation, error) {
	result := TableLineageCacheInvalidation{Reason: reason, Requested: len(obsoleteKeys)}
	if r == nil {
		return result, fmt.Errorf("lineage revision must not be nil")
	}
	if r.coordinator == nil {
		return result, fmt.Errorf("lineage revision has no coordinator")
	}
	r.coordinator.mu.Lock()
	defer r.coordinator.mu.Unlock()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return result, ErrTableLineageRevisionClosed
	}
	if err := r.ctx.Err(); err != nil {
		return result, err
	}
	committer, ok := r.cache.(TableLineageResultCacheRevisionCommitter)
	if !ok {
		return result, fmt.Errorf("lineage result cache does not support atomic revision commit")
	}
	result, err := committer.CommitRevision(r.executionContext, r.generation, entries, obsoleteKeys, reason)
	if err != nil {
		return result, err
	}
	r.closed = true
	r.terminalState = TableLineageRevisionCheckpointCommitted
	r.cancel()
	if r.coordinator.active[r.executionContext] == r {
		delete(r.coordinator.active, r.executionContext)
	}
	return result, nil
}

// Finish closes a revision after successful evaluation. It prevents further
// publication or cleanup, cancels its derived context to release waiters, and
// removes the revision from the coordinator's active set when it is still the
// current revision. Finish is idempotent.
func (r *TableLineageRevision) Finish() error {
	if r == nil {
		return fmt.Errorf("lineage revision must not be nil")
	}
	if r.coordinator == nil {
		return fmt.Errorf("lineage revision has no coordinator")
	}
	r.coordinator.mu.Lock()
	defer r.coordinator.mu.Unlock()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil
	}
	r.closed = true
	r.terminalState = TableLineageRevisionCheckpointCommitted
	r.cancel()
	if r.coordinator.active[r.executionContext] == r {
		delete(r.coordinator.active, r.executionContext)
	}
	return nil
}
