package runtime

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

var (
	ErrResourceRecoverySchedulerClosed = errors.New("resource recovery scheduler is closed")
	ErrResourceRecoveryQueueFull = errors.New("resource recovery queue is full")
)

// ResourceRecoverySchedulerConfig controls bounded retry execution.
type ResourceRecoverySchedulerConfig struct {
	Workers int
	QueueCapacity int
	MaxAttempts int
	BaseBackoff time.Duration
	MaxBackoff time.Duration
}

// ResourceRecoverySchedulerStats is a detached scheduler metrics snapshot.
type ResourceRecoverySchedulerStats struct {
	Queued int
	Running int
	Succeeded uint64
	Failed uint64
	Attempts uint64
}

// resourceRecoveryTask identifies one failed resource cleanup.
type resourceRecoveryTask struct {
	pool string
	key string
	ctx context.Context
}

type resourceRecoveryTaskKey struct {
	pool string
	key string
}

// ResourceRecoveryScheduler retries failed resource cleanups with bounded
// concurrency, bounded queue capacity, per-resource deduplication, and
// exponential backoff. Workers start when the scheduler is constructed.
type ResourceRecoveryScheduler struct {
	manager *ResourceManager
	config ResourceRecoverySchedulerConfig
	queue chan resourceRecoveryTask
	mu sync.Mutex
	closing bool
	pending map[resourceRecoveryTaskKey]struct{}
	running int
	succeeded uint64
	failed uint64
	attempts uint64
	workers sync.WaitGroup
	done chan struct{}
	closeOnce sync.Once
}

func NewResourceRecoveryScheduler(manager *ResourceManager, config ResourceRecoverySchedulerConfig) (*ResourceRecoveryScheduler, error) {
	if manager == nil { return nil, fmt.Errorf("nil resource manager") }
	if config.Workers <= 0 { config.Workers = 2 }
	if config.QueueCapacity <= 0 { config.QueueCapacity = 128 }
	if config.MaxAttempts <= 0 { config.MaxAttempts = 5 }
	if config.BaseBackoff <= 0 { config.BaseBackoff = 100 * time.Millisecond }
	if config.MaxBackoff <= 0 { config.MaxBackoff = 5 * time.Second }
	if config.MaxBackoff < config.BaseBackoff { return nil, fmt.Errorf("maximum backoff must be greater than or equal to base backoff") }
	s := &ResourceRecoveryScheduler{
		manager: manager, config: config, queue: make(chan resourceRecoveryTask, config.QueueCapacity),
		pending: make(map[resourceRecoveryTaskKey]struct{}), done: make(chan struct{}),
	}
	s.workers.Add(config.Workers)
	for i := 0; i < config.Workers; i++ { go s.worker() }
	go func() { s.workers.Wait(); close(s.done) }()
	return s, nil
}

// Schedule enqueues one failed cleanup. Duplicate pending or running tasks are
// coalesced. It never blocks; a full queue is reported to the caller.
func (s *ResourceRecoveryScheduler) Schedule(pool, key string) error {
	return s.ScheduleContext(context.Background(), pool, key)
}

// ScheduleContext enqueues a cleanup retry bound to ctx. Canceling ctx stops
// further attempts and interrupts an exponential-backoff wait.
func (s *ResourceRecoveryScheduler) ScheduleContext(ctx context.Context, pool, key string) error {
	if s == nil { return fmt.Errorf("nil resource recovery scheduler") }
	if ctx == nil { return fmt.Errorf("nil recovery task context") }
	if err := ctx.Err(); err != nil { return err }
	if pool == "" || key == "" { return fmt.Errorf("resource pool and key must not be empty") }
	task := resourceRecoveryTask{pool: pool, key: key, ctx: ctx}
	taskKey := resourceRecoveryTaskKey{pool: pool, key: key}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing { return ErrResourceRecoverySchedulerClosed }
	if _, exists := s.pending[taskKey]; exists { return nil }
	select {
	case s.queue <- task:
		s.pending[taskKey] = struct{}{}
		return nil
	default:
		return ErrResourceRecoveryQueueFull
	}
}

func (s *ResourceRecoveryScheduler) worker() {
	defer s.workers.Done()
	for task := range s.queue {
		s.mu.Lock()
		s.running++
		s.mu.Unlock()
		err := s.retry(task)
		s.mu.Lock()
		s.running--
		delete(s.pending, resourceRecoveryTaskKey{pool: task.pool, key: task.key})
		if err != nil { s.failed++ } else { s.succeeded++ }
		s.mu.Unlock()
	}
}

func (s *ResourceRecoveryScheduler) retry(task resourceRecoveryTask) error {
	var lastErr error
	for attempt := 1; attempt <= s.config.MaxAttempts; attempt++ {
		s.mu.Lock()
		s.attempts++
		s.mu.Unlock()
		if err := task.ctx.Err(); err != nil { return err }
		lastErr = s.manager.RetryCleanup(task.ctx, task.pool, task.key)
		if lastErr == nil { return nil }
		if attempt == s.config.MaxAttempts { break }
		delay := s.config.BaseBackoff
		for n := 1; n < attempt && delay < s.config.MaxBackoff; n++ {
			if delay > s.config.MaxBackoff/2 { delay = s.config.MaxBackoff; break }
			delay *= 2
		}
		if delay > s.config.MaxBackoff { delay = s.config.MaxBackoff }
		timer := time.NewTimer(delay)
		select {
		case <-timer.C:
		case <-task.ctx.Done():
			if !timer.Stop() { <-timer.C }
			return task.ctx.Err()
		}
	}
	return lastErr
}

// Stats returns current queue, worker, and outcome counters.
func (s *ResourceRecoveryScheduler) Stats() ResourceRecoverySchedulerStats {
	if s == nil { return ResourceRecoverySchedulerStats{} }
	s.mu.Lock()
	defer s.mu.Unlock()
	return ResourceRecoverySchedulerStats{
		Queued: len(s.queue), Running: s.running, Succeeded: s.succeeded,
		Failed: s.failed, Attempts: s.attempts,
	}
}

// Close stops accepting new work, drains queued tasks, and waits for workers.
// If ctx expires, shutdown continues in the background and Close returns ctx.Err().
func (s *ResourceRecoveryScheduler) Close(ctx context.Context) error {
	if s == nil { return nil }
	if ctx == nil { return fmt.Errorf("nil scheduler close context") }
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closing = true
		close(s.queue)
		s.mu.Unlock()
	})
	select {
	case <-s.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
