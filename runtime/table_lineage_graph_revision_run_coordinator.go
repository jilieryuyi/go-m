package runtime

import (
	"context"
	"fmt"
	"sync"
)

// TableLineageGraphRevisionRunCoordinator prevents duplicate concurrent
// revision runs for the same execution context when callers share a coordinator.
// Different execution contexts remain independent and may run concurrently.
// A coordinator is intended to be scoped to one result-cache instance.
type TableLineageGraphRevisionRunCoordinator struct {
	mu sync.Mutex
	entries map[string]*revisionRunLock
}

type revisionRunLock struct {
	token chan struct{}
	users int
}

// Run serializes planning, evaluation, and publication for executionContext.
// Waiting for the context lock is cancellation-aware: a queued run can abandon
// its turn without waiting for the current revision to finish.
func (c *TableLineageGraphRevisionRunCoordinator) Run(
	ctx context.Context,
	before TableLineageGraph,
	after TableLineageGraph,
	executionContext string,
	cache TableLineageResultCache,
	maxConcurrency int,
	evaluate TableLineageNodeEvaluator,
) (TableLineageGraphRevisionRunResult, error) {
	if c == nil {
		return TableLineageGraphRevisionRunResult{}, fmt.Errorf("revision run coordinator must not be nil")
	}
	if ctx == nil {
		return TableLineageGraphRevisionRunResult{}, fmt.Errorf("execution context must not be nil")
	}
	if err := ctx.Err(); err != nil {
		return TableLineageGraphRevisionRunResult{}, err
	}
	if executionContext == "" {
		return TableLineageGraphRevisionRunResult{}, fmt.Errorf("execution context must not be empty")
	}
	lock, err := c.acquire(ctx, executionContext)
	if err != nil {
		return TableLineageGraphRevisionRunResult{}, err
	}
	defer c.release(executionContext, lock)
	return RunTableLineageGraphRevision(ctx, before, after, executionContext, cache, maxConcurrency, evaluate)
}

func (c *TableLineageGraphRevisionRunCoordinator) acquire(ctx context.Context, key string) (*revisionRunLock, error) {
	c.mu.Lock()
	if c.entries == nil {
		c.entries = make(map[string]*revisionRunLock)
	}
	lock := c.entries[key]
	if lock == nil {
		lock = &revisionRunLock{token: make(chan struct{}, 1)}
		lock.token <- struct{}{}
		c.entries[key] = lock
	}
	lock.users++
	c.mu.Unlock()

	select {
	case <-ctx.Done():
		c.mu.Lock()
		lock.users--
		if lock.users == 0 {
			delete(c.entries, key)
		}
		c.mu.Unlock()
		return nil, ctx.Err()
	case <-lock.token:
		if err := ctx.Err(); err != nil {
			lock.token <- struct{}{}
			c.mu.Lock()
			lock.users--
			if lock.users == 0 {
				delete(c.entries, key)
			}
			c.mu.Unlock()
			return nil, err
		}
		return lock, nil
	}
}

func (c *TableLineageGraphRevisionRunCoordinator) release(key string, lock *revisionRunLock) {
	lock.token <- struct{}{}
	c.mu.Lock()
	lock.users--
	if lock.users == 0 {
		delete(c.entries, key)
	}
	c.mu.Unlock()
}
