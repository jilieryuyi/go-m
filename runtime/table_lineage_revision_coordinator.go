package runtime

import (
	"context"
	"fmt"
	"sync"
)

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
}

// NewTableLineageRevisionCoordinator creates a coordinator over a cache that
// supports generation-fenced publication and cleanup.
func NewTableLineageRevisionCoordinator(cache TableLineageResultCacheRevisionWriter) (*TableLineageRevisionCoordinator, error) {
	if isNilTableLineageResultCache(cache) {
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
	if c == nil || c.cache == nil {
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
	}
	if previous := c.active[executionContext]; previous != nil {
		previous.cancelRevision()
	}
	c.active[executionContext] = revision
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
// cancelled or superseded. Cancellation and publication are serialized by
// the revision mutex; the cache generation fence also protects against a
// newer revision started by another coordinator sharing the cache.
func (r *TableLineageRevision) Publish(entries []TableLineageCacheEntry) error {
	if r == nil {
		return fmt.Errorf("lineage revision must not be nil")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.ctx.Err(); err != nil {
		return err
	}
	if err := r.cache.SetManyForRevision(r.executionContext, r.generation, entries); err != nil {
		return err
	}
	return nil
}

// Cleanup removes obsolete keys only while this revision remains active.
func (r *TableLineageRevision) Cleanup(keys []string, reason string) (TableLineageCacheInvalidation, error) {
	result := TableLineageCacheInvalidation{Reason: reason, Requested: len(keys)}
	if r == nil {
		return result, fmt.Errorf("lineage revision must not be nil")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.ctx.Err(); err != nil {
		return result, err
	}
	return r.cache.DeleteManyForRevision(r.executionContext, r.generation, keys, reason)
}

// Cancel prevents subsequent publication and cleanup through this revision.
// It is safe to call repeatedly and concurrently with either operation.
func (r *TableLineageRevision) Cancel() {
	if r == nil {
		return
	}
	r.cancelRevision()
}

func (r *TableLineageRevision) cancelRevision() {
	r.mu.Lock()
	r.cancel()
	r.mu.Unlock()
}
