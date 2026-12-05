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
	mu sync.Mutex
	users int
}

// Run serializes planning, evaluation, and publication for executionContext.
// The lock covers the entire lifecycle: serializing only evaluation would still
// allow two callers to plan against the same pre-publication cache snapshot.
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
	if executionContext == "" {
		return TableLineageGraphRevisionRunResult{}, fmt.Errorf("execution context must not be empty")
	}
	lock := c.acquire(executionContext)
	defer c.release(executionContext, lock)
	return RunTableLineageGraphRevision(ctx, before, after, executionContext, cache, maxConcurrency, evaluate)
}

func (c *TableLineageGraphRevisionRunCoordinator) acquire(key string) *revisionRunLock {
	c.mu.Lock()
	if c.entries == nil {
		c.entries = make(map[string]*revisionRunLock)
	}
	lock := c.entries[key]
	if lock == nil {
		lock = &revisionRunLock{}
		c.entries[key] = lock
	}
	lock.users++
	c.mu.Unlock()

	lock.mu.Lock()
	return lock
}

func (c *TableLineageGraphRevisionRunCoordinator) release(key string, lock *revisionRunLock) {
	lock.mu.Unlock()
	c.mu.Lock()
	lock.users--
	if lock.users == 0 {
		delete(c.entries, key)
	}
	c.mu.Unlock()
}
