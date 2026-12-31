package runtime

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"sync/atomic"
	"os"
	"time"
)

var (
	ErrResourceRecoverySchedulerClosed = errors.New("resource recovery scheduler is closed")
	ErrResourceRecoveryQueueFull = errors.New("resource recovery queue is full")
	ErrResourceRecoveryTaskTimeout = errors.New("resource recovery task timed out")
	ErrResourceRecoveryTaskNotFound = errors.New("resource recovery task is not pending or running")
	ErrResourceRecoveryExecutorNotFound = errors.New("resource recovery executor is not registered")
	ErrResourceRecoveryInvalidTransition = errors.New("invalid resource recovery task state transition")
)

// ResourceRecoveryTaskState describes the durable lifecycle of a recovery task.
type ResourceRecoveryTaskState string

const (
	ResourceRecoveryTaskPending ResourceRecoveryTaskState = "pending"
	ResourceRecoveryTaskRunning ResourceRecoveryTaskState = "running"
	ResourceRecoveryTaskSucceeded ResourceRecoveryTaskState = "succeeded"
	ResourceRecoveryTaskFailed ResourceRecoveryTaskState = "failed"
	ResourceRecoveryTaskCanceled ResourceRecoveryTaskState = "canceled"
	ResourceRecoveryTaskTimedOut ResourceRecoveryTaskState = "timed_out"
)

// ResourceRecoveryTaskRecord is a detached, serializable task snapshot.
// ResourceRecoveryAttemptRecord captures one independently persisted cleanup attempt.
type ResourceRecoveryAttemptRecord struct {
	Number int `json:"number"`
	StartedAt time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at,omitempty"`
	State ResourceRecoveryTaskState `json:"state"`
	Error string `json:"error,omitempty"`
}

// ResourceRecoveryTaskEvent is an append-only audit entry emitted when a task
// is created or its durable state changes.
type ResourceRecoveryTaskEvent struct {
	Sequence uint64 `json:"sequence"`
	TaskID string `json:"task_id"`
	Pool string `json:"pool"`
	Key string `json:"key"`
	From ResourceRecoveryTaskState `json:"from,omitempty"`
	To ResourceRecoveryTaskState `json:"to"`
	Attempt int `json:"attempt,omitempty"`
	Error string `json:"error,omitempty"`
	At time.Time `json:"at"`
}

type ResourceRecoveryTaskEventStore interface {
	ListEvents(ctx context.Context, taskID string) ([]ResourceRecoveryTaskEvent, error)
}

func validResourceRecoveryTaskTransition(from, to ResourceRecoveryTaskState) bool {
	switch from {
	case "": return to == ResourceRecoveryTaskPending || to == ResourceRecoveryTaskRunning || to == ResourceRecoveryTaskSucceeded || to == ResourceRecoveryTaskFailed || to == ResourceRecoveryTaskCanceled || to == ResourceRecoveryTaskTimedOut
	case ResourceRecoveryTaskPending:
		return to == ResourceRecoveryTaskPending || to == ResourceRecoveryTaskRunning || to == ResourceRecoveryTaskSucceeded || to == ResourceRecoveryTaskFailed || to == ResourceRecoveryTaskCanceled || to == ResourceRecoveryTaskTimedOut
	case ResourceRecoveryTaskRunning:
		return to == ResourceRecoveryTaskRunning || to == ResourceRecoveryTaskPending || to == ResourceRecoveryTaskSucceeded || to == ResourceRecoveryTaskFailed || to == ResourceRecoveryTaskCanceled || to == ResourceRecoveryTaskTimedOut
	case ResourceRecoveryTaskSucceeded: return to == ResourceRecoveryTaskSucceeded
	case ResourceRecoveryTaskFailed, ResourceRecoveryTaskCanceled, ResourceRecoveryTaskTimedOut:
		return to == from || to == ResourceRecoveryTaskPending
	default: return false
	}
}

func validateResourceRecoveryTaskTransition(from, to ResourceRecoveryTaskState) error {
	if !validResourceRecoveryTaskTransition(from, to) { return fmt.Errorf("%w: %q -> %q", ErrResourceRecoveryInvalidTransition, from, to) }
	return nil
}

type ResourceRecoveryTaskRecord struct {
	ID string `json:"id"`
	Pool string `json:"pool"`
	Key string `json:"key"`
	Executor string `json:"executor,omitempty"`
	Payload []byte `json:"payload,omitempty"`
	Result []byte `json:"result,omitempty"`
	State ResourceRecoveryTaskState `json:"state"`
	Attempts int `json:"attempts"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	LastError string `json:"last_error,omitempty"`
	LeaseOwner string `json:"lease_owner,omitempty"`
	LeaseExpiresAt time.Time `json:"lease_expires_at,omitempty"`
	Priority int `json:"priority,omitempty"`
	DependsOn []string `json:"depends_on,omitempty"`
	History []ResourceRecoveryAttemptRecord `json:"history,omitempty"`
}

// ResourceRecoveryTaskStore persists recovery task state. Implementations must
// make Save an atomic upsert and return detached records from Get and List.
type ResourceRecoveryTaskStore interface {
	Save(ctx context.Context, record ResourceRecoveryTaskRecord) error
	Get(ctx context.Context, id string) (ResourceRecoveryTaskRecord, bool, error)
	List(ctx context.Context) ([]ResourceRecoveryTaskRecord, error)
}

// ResourceRecoveryTaskDeleter is an optional store capability used by
// terminal-history pruning. Keeping it separate preserves compatibility with
// existing custom ResourceRecoveryTaskStore implementations.
type ResourceRecoveryTaskDeleter interface {
	Delete(ctx context.Context, id string) error
}

// MemoryResourceRecoveryTaskStore is a concurrency-safe, process-local store.
// It is useful for tests and embedding; durable adapters can implement the same
// interface without adding dependencies to this package.
type MemoryResourceRecoveryTaskStore struct {
	mu sync.RWMutex
	records map[string]ResourceRecoveryTaskRecord
	events []ResourceRecoveryTaskEvent
	dispatcher *ResourceRecoveryTaskEventDispatcher
}

func cloneResourceRecoveryTaskRecord(record ResourceRecoveryTaskRecord) ResourceRecoveryTaskRecord {
	record.DependsOn = append([]string(nil), record.DependsOn...)
	record.Payload = append([]byte(nil), record.Payload...)
	record.Result = append([]byte(nil), record.Result...)
	record.History = append([]ResourceRecoveryAttemptRecord(nil), record.History...)
	return record
}

func NewMemoryResourceRecoveryTaskStore() *MemoryResourceRecoveryTaskStore {
	return &MemoryResourceRecoveryTaskStore{records: make(map[string]ResourceRecoveryTaskRecord), dispatcher: NewResourceRecoveryTaskEventDispatcher()}
}

func (s *MemoryResourceRecoveryTaskStore) Save(ctx context.Context, record ResourceRecoveryTaskRecord) error {
	if s == nil { return fmt.Errorf("nil recovery task store") }
	if ctx == nil { return fmt.Errorf("nil recovery task store context") }
	if err := ctx.Err(); err != nil { return err }
	if record.ID == "" || record.Pool == "" || record.Key == "" { return fmt.Errorf("recovery task ID, pool, and key must not be empty") }
	if record.State == "" { return fmt.Errorf("recovery task state must not be empty") }
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.records == nil { s.records = make(map[string]ResourceRecoveryTaskRecord) }
	previous, exists := s.records[record.ID]
	from := ResourceRecoveryTaskState("")
	if exists { from = previous.State }
	if err := validateResourceRecoveryTaskTransition(from, record.State); err != nil { return err }
	if !exists || from != record.State {
		event := ResourceRecoveryTaskEvent{Sequence:uint64(len(s.events)+1), TaskID:record.ID, Pool:record.Pool, Key:record.Key, From:from, To:record.State, Attempt:record.Attempts, Error:record.LastError, At:time.Now()}
		s.events = append(s.events, event)
		if s.dispatcher != nil { s.dispatcher.Publish(event) }
	}
	s.records[record.ID] = cloneResourceRecoveryTaskRecord(record)
	return nil
}

func (s *MemoryResourceRecoveryTaskStore) Get(ctx context.Context, id string) (ResourceRecoveryTaskRecord, bool, error) {
	if s == nil { return ResourceRecoveryTaskRecord{}, false, fmt.Errorf("nil recovery task store") }
	if ctx == nil { return ResourceRecoveryTaskRecord{}, false, fmt.Errorf("nil recovery task store context") }
	if err := ctx.Err(); err != nil { return ResourceRecoveryTaskRecord{}, false, err }
	s.mu.RLock()
	record, ok := s.records[id]
	s.mu.RUnlock()
	return cloneResourceRecoveryTaskRecord(record), ok, nil
}

func (s *MemoryResourceRecoveryTaskStore) Delete(ctx context.Context, id string) error {
	if s == nil { return fmt.Errorf("nil recovery task store") }
	if ctx == nil { return fmt.Errorf("nil recovery task store context") }
	if err := ctx.Err(); err != nil { return err }
	s.mu.Lock()
	delete(s.records, id)
	s.mu.Unlock()
	return nil
}

func (s *MemoryResourceRecoveryTaskStore) SubscribeTaskEvents(filter ResourceRecoveryTaskEventFilter, buffer int) (*ResourceRecoveryTaskEventSubscription, error) {
	if s == nil { return nil, fmt.Errorf("nil recovery task store") }
	s.mu.Lock()
	if s.dispatcher == nil { s.dispatcher = NewResourceRecoveryTaskEventDispatcher() }
	dispatcher := s.dispatcher
	s.mu.Unlock()
	return dispatcher.Subscribe(filter, buffer)
}

func (s *MemoryResourceRecoveryTaskStore) ListEvents(ctx context.Context, taskID string) ([]ResourceRecoveryTaskEvent, error) {
	if s == nil { return nil, fmt.Errorf("nil recovery task store") }
	if ctx == nil { return nil, fmt.Errorf("nil recovery task store context") }
	if err := ctx.Err(); err != nil { return nil, err }
	s.mu.RLock()
	events := make([]ResourceRecoveryTaskEvent, 0, len(s.events))
	for _, event := range s.events { if taskID == "" || event.TaskID == taskID { events = append(events, event) } }
	s.mu.RUnlock()
	return events, nil
}

func (s *MemoryResourceRecoveryTaskStore) List(ctx context.Context) ([]ResourceRecoveryTaskRecord, error) {
	if s == nil { return nil, fmt.Errorf("nil recovery task store") }
	if ctx == nil { return nil, fmt.Errorf("nil recovery task store context") }
	if err := ctx.Err(); err != nil { return nil, err }
	s.mu.RLock()
	records := make([]ResourceRecoveryTaskRecord, 0, len(s.records))
	for _, record := range s.records { records = append(records, cloneResourceRecoveryTaskRecord(record)) }
	s.mu.RUnlock()
	sort.Slice(records, func(i, j int) bool { return records[i].ID < records[j].ID })
	return records, nil
}

// ResourceRecoverySchedulerConfig controls bounded retry execution.
// LeaseDuration controls how long a Running task is owned before its lease must
// be renewed. TaskTimeout bounds each cleanup attempt; zero disables that bound.
// PriorityAgingInterval raises a queued task's effective priority by one per
// elapsed interval; zero disables aging and preserves strict priority ordering.
// ResourceRecoveryTaskOptions controls optional scheduling order and prerequisites.
type ResourceRecoveryTaskOptions struct {
	Priority int
	DependsOn []string
	Executor string
	Payload []byte
}

// ResourceRecoveryExecutor executes one durable task. Implementations should
// make side effects idempotent because a process crash may cause a retry.
type ResourceRecoveryExecutor func(context.Context, ResourceRecoveryTaskRecord) ([]byte, error)

type ResourceRecoverySchedulerConfig struct {
	Workers int
	QueueCapacity int
	MaxAttempts int
	BaseBackoff time.Duration
	MaxBackoff time.Duration
	LeaseDuration time.Duration
	TaskTimeout time.Duration
	PriorityAgingInterval time.Duration
	// PoolConcurrencyLimits caps simultaneously running tasks per pool name.
	// Unspecified pools are limited only by the global Workers setting.
	PoolConcurrencyLimits map[string]int
	Executors map[string]ResourceRecoveryExecutor
	Store ResourceRecoveryTaskStore
}

// ResourceRecoverySchedulerStats is a detached scheduler metrics snapshot.
// TotalQueueWait and TotalExecutionTime are cumulative durations since startup;
// queue wait includes time spent waiting for task dependencies.
type ResourceRecoverySchedulerStats struct {
	Queued int
	Running int
	Succeeded uint64
	Failed uint64
	Canceled uint64
	TimedOut uint64
	Attempts uint64
	TotalQueueWait time.Duration
	TotalExecutionTime time.Duration
	PoolRunning map[string]int
	PoolQueued map[string]int
}

// resourceRecoveryTask identifies one failed resource cleanup.
type resourceRecoveryTask struct {
	pool string
	key string
	ctx context.Context
	record ResourceRecoveryTaskRecord
	sequence uint64
}

type resourceRecoveryTaskKey struct {
	pool string
	key string
}

// ResourceRecoveryScheduler retries failed resource cleanups with bounded
// concurrency, a bounded queue, durable task-state abstraction, lease renewal,
// per-attempt timeouts, and deduplication. Only one active scheduler may own a
// given task store; startup rejects records that still carry an unexpired lease.
type ResourceRecoveryScheduler struct {
	manager *ResourceManager
	config ResourceRecoverySchedulerConfig
	store ResourceRecoveryTaskStore
	executors map[string]ResourceRecoveryExecutor
	queue []resourceRecoveryTask
	queueCapacity int
	queueChanged *sync.Cond
	queueSequence uint64
	mu sync.Mutex
	closing bool
	paused bool
	pending map[resourceRecoveryTaskKey]struct{}
	cancels map[resourceRecoveryTaskKey]context.CancelFunc
	running int
	runningByPool map[string]int
	succeeded uint64
	failed uint64
	canceled uint64
	timedOut uint64
	attempts uint64
	totalQueueWait time.Duration
	totalExecutionTime time.Duration
	workers sync.WaitGroup
	done chan struct{}
	closeOnce sync.Once
	owner string
}

var recoverySchedulerOwnerSequence uint64

func NewResourceRecoveryScheduler(manager *ResourceManager, config ResourceRecoverySchedulerConfig) (*ResourceRecoveryScheduler, error) {
	if manager == nil { return nil, fmt.Errorf("nil resource manager") }
	if config.Workers <= 0 { config.Workers = 2 }
	if config.QueueCapacity <= 0 { config.QueueCapacity = 128 }
	if config.MaxAttempts <= 0 { config.MaxAttempts = 5 }
	if config.BaseBackoff <= 0 { config.BaseBackoff = 100 * time.Millisecond }
	if config.MaxBackoff <= 0 { config.MaxBackoff = 5 * time.Second }
	if config.MaxBackoff < config.BaseBackoff { return nil, fmt.Errorf("maximum backoff must be greater than or equal to base backoff") }
	if config.LeaseDuration <= 0 { config.LeaseDuration = 30 * time.Second }
	if config.TaskTimeout < 0 { return nil, fmt.Errorf("task timeout must not be negative") }
	if config.PriorityAgingInterval < 0 { return nil, fmt.Errorf("priority aging interval must not be negative") }
	for pool, limit := range config.PoolConcurrencyLimits {
		if pool == "" { return nil, fmt.Errorf("pool concurrency limit name must not be empty") }
		if limit <= 0 { return nil, fmt.Errorf("pool %q concurrency limit must be positive", pool) }
	}
	limits := make(map[string]int, len(config.PoolConcurrencyLimits))
	for pool, limit := range config.PoolConcurrencyLimits { limits[pool] = limit }
	config.PoolConcurrencyLimits = limits
	executors := make(map[string]ResourceRecoveryExecutor, len(config.Executors))
	for name, executor := range config.Executors {
		if name == "" || executor == nil { return nil, fmt.Errorf("executor names and functions must not be empty") }
		executors[name] = executor
	}
	config.Executors = executors
	store := config.Store
	if store == nil { store = NewMemoryResourceRecoveryTaskStore() }
	s := &ResourceRecoveryScheduler{
		manager: manager, config: config, store: store, executors: executors,
		runningByPool: make(map[string]int),
		queueCapacity: config.QueueCapacity,
		pending: make(map[resourceRecoveryTaskKey]struct{}), cancels: make(map[resourceRecoveryTaskKey]context.CancelFunc), done: make(chan struct{}),
		owner: fmt.Sprintf("%d-%d", os.Getpid(), atomic.AddUint64(&recoverySchedulerOwnerSequence, 1)),
	}
	s.queueChanged = sync.NewCond(&s.mu)
	// Restore unfinished work before starting workers, so queue-capacity errors
	// are reported synchronously and no partially initialized goroutines escape.
	records, err := store.List(context.Background())
	if err != nil { return nil, fmt.Errorf("list persisted recovery tasks: %w", err) }
	for _, record := range records {
		if record.State != ResourceRecoveryTaskPending && record.State != ResourceRecoveryTaskRunning { continue }
		if err := s.validateDependencyGraph(context.Background(), record.ID, record.DependsOn); err != nil {
			return nil, fmt.Errorf("persisted recovery task %q has invalid dependencies: %w", record.ID, err)
		}
		seenDependencies := make(map[string]struct{}, len(record.DependsOn))
		for _, dependencyID := range record.DependsOn {
			if dependencyID == "" || dependencyID == record.ID { return nil, fmt.Errorf("persisted recovery task %q has invalid dependency %q", record.ID, dependencyID) }
			if _, duplicate := seenDependencies[dependencyID]; duplicate { return nil, fmt.Errorf("persisted recovery task %q has duplicate dependency %q", record.ID, dependencyID) }
			seenDependencies[dependencyID] = struct{}{}
			if _, exists, err := store.Get(context.Background(), dependencyID); err != nil {
				return nil, fmt.Errorf("read dependency %q for persisted task %q: %w", dependencyID, record.ID, err)
			} else if !exists {
				return nil, fmt.Errorf("persisted recovery task %q references missing dependency %q", record.ID, dependencyID)
			}
		}
		if record.Executor != "" {
			if _, exists := s.executors[record.Executor]; !exists { return nil, fmt.Errorf("%w: %s", ErrResourceRecoveryExecutorNotFound, record.Executor) }
		}
		if record.Pool == "" || record.Key == "" || record.ID != recoveryTaskID(record.Pool, record.Key) {
			return nil, fmt.Errorf("persisted recovery task %q has an invalid identity", record.ID)
		}
		if record.State == ResourceRecoveryTaskRunning && !record.LeaseExpiresAt.IsZero() && record.LeaseExpiresAt.After(time.Now()) {
			return nil, fmt.Errorf("persisted recovery task %q still has an active lease until %s", record.ID, record.LeaseExpiresAt.Format(time.RFC3339Nano))
		}
		if len(s.queue) >= s.queueCapacity { return nil, fmt.Errorf("persisted recovery tasks exceed queue capacity %d", config.QueueCapacity) }
		record.State = ResourceRecoveryTaskPending
		record.LeaseOwner = ""
		record.LeaseExpiresAt = time.Time{}
		record.UpdatedAt = time.Now()
		if err := store.Save(context.Background(), record); err != nil { return nil, fmt.Errorf("reset persisted recovery task %q: %w", record.ID, err) }
		taskCtx, taskCancel := context.WithCancel(context.Background())
		task := resourceRecoveryTask{pool: record.Pool, key: record.Key, ctx: taskCtx, record: record}
		s.cancels[resourceRecoveryTaskKey{pool: record.Pool, key: record.Key}] = taskCancel
		s.queueSequence++
		task.sequence = s.queueSequence
		s.queue = append(s.queue, task)
		s.pending[resourceRecoveryTaskKey{pool: record.Pool, key: record.Key}] = struct{}{}
	}
	s.workers.Add(config.Workers)
	s.queueChanged.Broadcast()
	for i := 0; i < config.Workers; i++ { go s.worker() }
	go func() { s.workers.Wait(); close(s.done) }()
	return s, nil
}

func recoveryTaskID(pool, key string) string { return pool + "\x00" + key }

// Schedule enqueues one failed cleanup. Duplicate pending or running tasks are
// coalesced. It never blocks; a full queue is reported to the caller.
func (s *ResourceRecoveryScheduler) Schedule(pool, key string) error {
	return s.ScheduleContext(context.Background(), pool, key)
}

// ScheduleContext enqueues a cleanup retry bound to ctx. Canceling ctx stops
// further attempts and interrupts an exponential-backoff wait.
func (s *ResourceRecoveryScheduler) ScheduleContext(ctx context.Context, pool, key string) error {
	return s.ScheduleWithOptions(ctx, pool, key, ResourceRecoveryTaskOptions{})
}

// ScheduleWithOptions schedules cleanup with descending priority and optional
// success dependencies. A task is eligible only after every dependency succeeds.
func (s *ResourceRecoveryScheduler) ScheduleWithOptions(ctx context.Context, pool, key string, options ResourceRecoveryTaskOptions) error {
	if s == nil { return fmt.Errorf("nil resource recovery scheduler") }
	if ctx == nil { return fmt.Errorf("nil recovery task context") }
	if err := ctx.Err(); err != nil { return err }
	if pool == "" || key == "" { return fmt.Errorf("resource pool and key must not be empty") }
	taskKey := resourceRecoveryTaskKey{pool: pool, key: key}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing { return ErrResourceRecoverySchedulerClosed }
	if _, exists := s.pending[taskKey]; exists { return nil }
	if len(s.queue) >= s.queueCapacity { return ErrResourceRecoveryQueueFull }
	now := time.Now()
	record := ResourceRecoveryTaskRecord{
		ID: recoveryTaskID(pool, key), Pool: pool, Key: key,
		State: ResourceRecoveryTaskPending, CreatedAt: now, UpdatedAt: now,
		Priority: options.Priority, DependsOn: append([]string(nil), options.DependsOn...),
		Executor: options.Executor, Payload: append([]byte(nil), options.Payload...),
	}
	if existing, ok, err := s.store.Get(ctx, record.ID); err != nil {
		return fmt.Errorf("read recovery task before scheduling: %w", err)
	} else if ok {
		if existing.State == ResourceRecoveryTaskSucceeded { return nil }
		if existing.State == ResourceRecoveryTaskPending || existing.State == ResourceRecoveryTaskRunning {
			record.CreatedAt = existing.CreatedAt
			record.Attempts = existing.Attempts
		}
	}
	if record.Executor != "" {
		if _, exists := s.executors[record.Executor]; !exists { return fmt.Errorf("%w: %s", ErrResourceRecoveryExecutorNotFound, record.Executor) }
	}
	if err := s.validateDependencyGraph(ctx, record.ID, record.DependsOn); err != nil { return err }
	seen := make(map[string]struct{}, len(record.DependsOn))
	for _, dependencyID := range record.DependsOn {
		if dependencyID == "" || dependencyID == record.ID { return fmt.Errorf("invalid recovery task dependency %q", dependencyID) }
		if _, duplicate := seen[dependencyID]; duplicate { return fmt.Errorf("duplicate recovery task dependency %q", dependencyID) }
		seen[dependencyID] = struct{}{}
		if _, exists, err := s.store.Get(ctx, dependencyID); err != nil {
			return fmt.Errorf("read recovery dependency %q: %w", dependencyID, err)
		} else if !exists {
			return fmt.Errorf("recovery dependency %q does not exist", dependencyID)
		}
	}
	if err := s.store.Save(ctx, record); err != nil {
		return fmt.Errorf("persist recovery task before scheduling: %w", err)
	}
	taskCtx, taskCancel := context.WithCancel(ctx)
	task := resourceRecoveryTask{pool: pool, key: key, ctx: taskCtx, record: record}
	s.cancels[taskKey] = taskCancel
	s.queueSequence++
	task.sequence = s.queueSequence
	s.queue = append(s.queue, task)
	s.pending[taskKey] = struct{}{}
	s.queueChanged.Signal()
	return nil
}


// Pause prevents workers from claiming additional queued tasks. Running tasks
// continue; cancellation and Close remain available while paused.
func (s *ResourceRecoveryScheduler) Pause() error {
	if s == nil { return fmt.Errorf("nil resource recovery scheduler") }
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing { return ErrResourceRecoverySchedulerClosed }
	s.paused = true
	return nil
}

// Resume allows workers to claim queued tasks after a Pause.
func (s *ResourceRecoveryScheduler) Resume() error {
	if s == nil { return fmt.Errorf("nil resource recovery scheduler") }
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing { return ErrResourceRecoverySchedulerClosed }
	s.paused = false
	s.queueChanged.Broadcast()
	return nil
}

// CancelTask cancels a queued or running task. Queued work is removed and
// persisted as Canceled immediately; running work receives context cancellation.
func (s *ResourceRecoveryScheduler) CancelTask(pool, key string) error {
	if s == nil { return fmt.Errorf("nil resource recovery scheduler") }
	if pool == "" || key == "" { return fmt.Errorf("resource pool and key must not be empty") }
	taskKey := resourceRecoveryTaskKey{pool: pool, key: key}
	s.mu.Lock()
	defer s.mu.Unlock()
	cancel := s.cancels[taskKey]
	if cancel == nil { return ErrResourceRecoveryTaskNotFound }
	cancel()
	for i, task := range s.queue {
		if task.pool != pool || task.key != key { continue }
		task.record.State = ResourceRecoveryTaskCanceled
		task.record.LastError = context.Canceled.Error()
		task.record.UpdatedAt = time.Now()
		if err := s.store.Save(context.Background(), task.record); err != nil {
			return fmt.Errorf("persist canceled recovery task: %w", err)
		}
		s.queue = append(s.queue[:i], s.queue[i+1:]...)
		delete(s.pending, taskKey)
		delete(s.cancels, taskKey)
		s.canceled++
		cancel()
		s.queueChanged.Broadcast()
		return nil
	}
	// The task has already been claimed by a worker. The worker persists the
	// canceled terminal state after its cleanup callback observes the context.
	return nil
}

// validateDependencyGraph prevents a rescheduled task from introducing a
// cycle through dependencies already persisted in the task store.
func (s *ResourceRecoveryScheduler) validateDependencyGraph(ctx context.Context, taskID string, dependencies []string) error {
	records, err := s.store.List(ctx)
	if err != nil { return fmt.Errorf("list recovery tasks for dependency validation: %w", err) }
	graph := make(map[string][]string, len(records))
	for _, record := range records { graph[record.ID] = record.DependsOn }
	visited := make(map[string]bool)
	var visit func(string) error
	visit = func(id string) error {
		if id == taskID { return fmt.Errorf("recovery dependency would create a cycle involving task %q", taskID) }
		if visited[id] { return nil }
		visited[id] = true
		for _, next := range graph[id] {
			if err := visit(next); err != nil { return err }
		}
		return nil
	}
	for _, id := range dependencies {
		if err := visit(id); err != nil { return err }
	}
	return nil
}

func (s *ResourceRecoveryScheduler) dependenciesReady(task resourceRecoveryTask) (bool, error) {
	for _, id := range task.record.DependsOn {
		record, exists, err := s.store.Get(context.Background(), id)
		if err != nil { return false, fmt.Errorf("read dependency %q: %w", id, err) }
		if !exists { return false, fmt.Errorf("dependency %q disappeared", id) }
		switch record.State {
		case ResourceRecoveryTaskSucceeded:
			continue
		case ResourceRecoveryTaskFailed, ResourceRecoveryTaskCanceled, ResourceRecoveryTaskTimedOut:
			return false, fmt.Errorf("dependency %q ended in state %q", id, record.State)
		case ResourceRecoveryTaskPending, ResourceRecoveryTaskRunning:
			return false, nil
		default:
			return false, fmt.Errorf("dependency %q has invalid state %q", id, record.State)
		}
	}
	return true, nil
}

// effectivePriority gradually raises waiting tasks to prevent starvation.
// Aging is opt-in; a zero interval preserves strict configured priorities.
func (s *ResourceRecoveryScheduler) effectivePriority(task resourceRecoveryTask) int64 {
	priority := int64(task.record.Priority)
	interval := s.config.PriorityAgingInterval
	if interval <= 0 { return priority }
	queuedAt := task.record.CreatedAt
	if queuedAt.IsZero() { queuedAt = task.record.UpdatedAt }
	if queuedAt.IsZero() { return priority }
	waited := time.Since(queuedAt)
	if waited <= 0 { return priority }
	return priority + int64(waited/interval)
}

func (s *ResourceRecoveryScheduler) nextTask() (resourceRecoveryTask, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for {
		if s.paused && !s.closing {
			s.queueChanged.Wait()
			continue
		}
		best := -1
		for i := 0; i < len(s.queue); i++ {
			task := s.queue[i]
			ready, dependencyErr := s.dependenciesReady(task)
			if dependencyErr != nil {
				task.record.State = ResourceRecoveryTaskFailed
				for _, dependencyID := range task.record.DependsOn {
					dependency, exists, readErr := s.store.Get(context.Background(), dependencyID)
					if readErr == nil && exists {
						switch dependency.State {
						case ResourceRecoveryTaskCanceled:
							task.record.State = ResourceRecoveryTaskCanceled
						case ResourceRecoveryTaskTimedOut:
							task.record.State = ResourceRecoveryTaskTimedOut
						}
						if task.record.State != ResourceRecoveryTaskFailed { break }
					}
				}
				task.record.LastError = dependencyErr.Error()
				task.record.UpdatedAt = time.Now()
				_ = s.store.Save(context.Background(), task.record)
				delete(s.pending, resourceRecoveryTaskKey{pool: task.pool, key: task.key})
				switch task.record.State {
				case ResourceRecoveryTaskCanceled: s.canceled++
				case ResourceRecoveryTaskTimedOut: s.timedOut++
				default: s.failed++
				}
				s.queue = append(s.queue[:i], s.queue[i+1:]...)
				i--
				continue
			}
			if !ready { continue }
			if limit := s.config.PoolConcurrencyLimits[task.pool]; limit > 0 && s.runningByPool[task.pool] >= limit { continue }
			if best < 0 || s.effectivePriority(task) > s.effectivePriority(s.queue[best]) ||
				(s.effectivePriority(task) == s.effectivePriority(s.queue[best]) && task.sequence < s.queue[best].sequence) {
				best = i
			}
		}
		if best >= 0 {
			task := s.queue[best]
			s.queue = append(s.queue[:best], s.queue[best+1:]...)
			s.running++
			s.runningByPool[task.pool]++
			queuedAt := task.record.CreatedAt
			if !queuedAt.IsZero() { s.totalQueueWait += time.Since(queuedAt) }
			return task, true
		}
		if s.closing && len(s.queue) == 0 { return resourceRecoveryTask{}, false }
		if s.closing && s.running > 0 {
			s.queueChanged.Wait()
			continue
		}
		if s.closing {
			for _, task := range s.queue {
				task.record.State = ResourceRecoveryTaskCanceled
				task.record.LastError = "recovery dependency cannot complete during scheduler shutdown"
				task.record.UpdatedAt = time.Now()
				_ = s.store.Save(context.Background(), task.record)
				delete(s.pending, resourceRecoveryTaskKey{pool: task.pool, key: task.key})
				s.canceled++
			}
			s.queue = nil
			return resourceRecoveryTask{}, false
		}
		s.queueChanged.Wait()
	}
}

func (s *ResourceRecoveryScheduler) worker() {
	defer s.workers.Done()
	for {
		task, ok := s.nextTask()
		if !ok { return }
		err := s.retry(task)
		s.mu.Lock()
		s.running--
		s.runningByPool[task.pool]--
		if s.runningByPool[task.pool] == 0 { delete(s.runningByPool, task.pool) }
		taskKey := resourceRecoveryTaskKey{pool: task.pool, key: task.key}
		delete(s.pending, taskKey)
		if cancel := s.cancels[taskKey]; cancel != nil { cancel(); delete(s.cancels, taskKey) }
		if err == nil { s.succeeded++
		} else if errors.Is(err, ErrResourceRecoveryTaskTimeout) { s.timedOut++
		} else if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) { s.canceled++
		} else { s.failed++ }
		s.queueChanged.Broadcast()
		s.mu.Unlock()
	}
}

func (s *ResourceRecoveryScheduler) retryCleanupWithLease(ctx context.Context, pool, key string, record ResourceRecoveryTaskRecord) ([]byte, error) {
	taskCtx := ctx
	cancel := func() {}
	if s.config.TaskTimeout > 0 {
		taskCtx, cancel = context.WithTimeout(ctx, s.config.TaskTimeout)
	}
	defer cancel()

	heartbeatDone := make(chan struct{})
	heartbeatStop := make(chan struct{})
	heartbeatErr := make(chan error, 1)
	interval := s.config.LeaseDuration / 3
	if interval <= 0 { interval = time.Millisecond }
	go func() {
		defer close(heartbeatDone)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-taskCtx.Done():
				return
			case <-heartbeatStop:
				return
			case <-ticker.C:
				current, ok, err := s.store.Get(context.Background(), record.ID)
				if err != nil {
					select { case heartbeatErr <- fmt.Errorf("read recovery lease: %w", err): default: }
					cancel()
					return
				}
				if !ok || current.LeaseOwner != s.owner || current.State != ResourceRecoveryTaskRunning {
					select { case heartbeatErr <- fmt.Errorf("recovery lease ownership lost for task %q", record.ID): default: }
					cancel()
					return
				}
				current.LeaseExpiresAt = time.Now().Add(s.config.LeaseDuration)
				current.UpdatedAt = time.Now()
				if err := s.store.Save(context.Background(), current); err != nil {
					select { case heartbeatErr <- fmt.Errorf("renew recovery lease: %w", err): default: }
					cancel()
					return
				}
			}
		}
	}()

	var result []byte
	var err error
	if record.Executor == "" {
		err = s.manager.RetryCleanup(taskCtx, pool, key)
	} else if executor := s.executors[record.Executor]; executor == nil {
		err = fmt.Errorf("%w: %s", ErrResourceRecoveryExecutorNotFound, record.Executor)
	} else {
		result, err = executor(taskCtx, cloneResourceRecoveryTaskRecord(record))
	}
	timedOut := s.config.TaskTimeout > 0 && ctx.Err() == nil && errors.Is(taskCtx.Err(), context.DeadlineExceeded)
	close(heartbeatStop)
	cancel()
	<-heartbeatDone
	select {
	case leaseErr := <-heartbeatErr:
		if err == nil { err = leaseErr } else { err = errors.Join(err, leaseErr) }
	default:
	}
	if timedOut {
		return nil, fmt.Errorf("%w: %v", ErrResourceRecoveryTaskTimeout, err)
	}
	return result, err
}

func (s *ResourceRecoveryScheduler) retry(task resourceRecoveryTask) error {
	record := task.record
	for attempt := record.Attempts + 1; attempt <= s.config.MaxAttempts; attempt++ {
		if err := task.ctx.Err(); err != nil {
			record.State = ResourceRecoveryTaskCanceled
			record.LastError = err.Error()
			record.UpdatedAt = time.Now()
			_ = s.store.Save(context.Background(), record)
			return err
		}
		record.State = ResourceRecoveryTaskRunning
		record.Attempts = attempt
		record.LeaseOwner = s.owner
		record.LeaseExpiresAt = time.Now().Add(s.config.LeaseDuration)
		record.UpdatedAt = time.Now()
		if err := s.store.Save(task.ctx, record); err != nil { return fmt.Errorf("persist running recovery task: %w", err) }
		s.mu.Lock()
		s.attempts++
		s.mu.Unlock()
		attemptStarted := time.Now()
		result, err := s.retryCleanupWithLease(task.ctx, task.pool, task.key, record)
		attemptFinished := time.Now()
		attemptRecord := ResourceRecoveryAttemptRecord{Number: attempt, StartedAt: attemptStarted, FinishedAt: attemptFinished}
		s.mu.Lock()
		s.totalExecutionTime += attemptFinished.Sub(attemptStarted)
		s.mu.Unlock()
		if err == nil {
			attemptRecord.State = ResourceRecoveryTaskSucceeded
			record.History = append(record.History, attemptRecord)
			record.State = ResourceRecoveryTaskSucceeded
			record.Result = append([]byte(nil), result...)
			record.LeaseOwner = ""
			record.LeaseExpiresAt = time.Time{}
			record.LastError = ""
			record.UpdatedAt = time.Now()
			if saveErr := s.store.Save(context.Background(), record); saveErr != nil { return fmt.Errorf("persist successful recovery task: %w", saveErr) }
			return nil
		}
		record.LastError = err.Error()
		attemptRecord.Error = err.Error()
		attemptRecord.State = ResourceRecoveryTaskFailed
		if errors.Is(err, ErrResourceRecoveryTaskTimeout) { attemptRecord.State = ResourceRecoveryTaskTimedOut }
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) { attemptRecord.State = ResourceRecoveryTaskCanceled }
		record.History = append(record.History, attemptRecord)
		record.UpdatedAt = time.Now()
		if errors.Is(err, ErrResourceRecoveryTaskTimeout) {
			record.State = ResourceRecoveryTaskTimedOut
			record.LeaseOwner = ""
			record.LeaseExpiresAt = time.Time{}
			_ = s.store.Save(context.Background(), record)
			return err
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			record.State = ResourceRecoveryTaskCanceled
			record.LeaseOwner = ""
			record.LeaseExpiresAt = time.Time{}
			_ = s.store.Save(context.Background(), record)
			return err
		}
		if attempt == s.config.MaxAttempts {
			record.State = ResourceRecoveryTaskFailed
			record.LeaseOwner = ""
			record.LeaseExpiresAt = time.Time{}
			_ = s.store.Save(context.Background(), record)
			return err
		}
		record.State = ResourceRecoveryTaskPending
		record.LeaseOwner = ""
		record.LeaseExpiresAt = time.Time{}
		if saveErr := s.store.Save(context.Background(), record); saveErr != nil { return fmt.Errorf("persist retrying recovery task: %w", saveErr) }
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
			timer.Stop()
			record.State = ResourceRecoveryTaskCanceled
			record.LastError = task.ctx.Err().Error()
			record.UpdatedAt = time.Now()
			_ = s.store.Save(context.Background(), record)
			return task.ctx.Err()
		}
	}
	record.State = ResourceRecoveryTaskFailed
	record.UpdatedAt = time.Now()
	_ = s.store.Save(context.Background(), record)
	return fmt.Errorf("recovery task %q exhausted attempts", record.ID)
}

// Task returns one persisted task snapshot.
func (s *ResourceRecoveryScheduler) Task(ctx context.Context, pool, key string) (ResourceRecoveryTaskRecord, bool, error) {
	if s == nil { return ResourceRecoveryTaskRecord{}, false, fmt.Errorf("nil resource recovery scheduler") }
	return s.store.Get(ctx, recoveryTaskID(pool, key))
}

// TaskEvents returns the durable state-transition history for one task.
// Events remain available after terminal task snapshots have been pruned.
func (s *ResourceRecoveryScheduler) TaskEvents(ctx context.Context, pool, key string) ([]ResourceRecoveryTaskEvent, error) {
	if s == nil { return nil, fmt.Errorf("nil resource recovery scheduler") }
	if ctx == nil { return nil, fmt.Errorf("nil task event context") }
	if pool == "" || key == "" { return nil, fmt.Errorf("resource pool and key must not be empty") }
	eventStore, ok := s.store.(ResourceRecoveryTaskEventStore)
	if !ok { return nil, fmt.Errorf("recovery task store does not support event history") }
	return eventStore.ListEvents(ctx, recoveryTaskID(pool, key))
}

// SubscribeTaskEvents registers a bounded, non-blocking live event subscription.
// Events emitted before subscription are available through TaskEvents replay.
func (s *ResourceRecoveryScheduler) SubscribeTaskEvents(filter ResourceRecoveryTaskEventFilter, buffer int) (*ResourceRecoveryTaskEventSubscription, error) {
	if s == nil { return nil, fmt.Errorf("nil resource recovery scheduler") }
	subscriber, ok := s.store.(interface { SubscribeTaskEvents(ResourceRecoveryTaskEventFilter, int) (*ResourceRecoveryTaskEventSubscription, error) })
	if !ok { return nil, fmt.Errorf("recovery task store does not support live event subscriptions") }
	return subscriber.SubscribeTaskEvents(filter, buffer)
}

// Tasks returns all persisted task snapshots in deterministic ID order.
func (s *ResourceRecoveryScheduler) Tasks(ctx context.Context) ([]ResourceRecoveryTaskRecord, error) {
	if s == nil { return nil, fmt.Errorf("nil resource recovery scheduler") }
	return s.store.List(ctx)
}

// PruneTerminalTasks removes terminal task history according to the supplied
// retention limits. maxRecords keeps at most that many newest terminal records
// (zero disables the count limit); maxAge removes terminal records older than
// the duration (zero disables age-based pruning). Pending and Running records
// are never removed. If both limits are set, either limit may cause deletion.
// The operation is deterministic and may partially complete if the store
// returns an error; the returned count reports successful deletions.
func (s *ResourceRecoveryScheduler) PruneTerminalTasks(ctx context.Context, maxRecords int, maxAge time.Duration) (int, error) {
	if s == nil { return 0, fmt.Errorf("nil resource recovery scheduler") }
	if ctx == nil { return 0, fmt.Errorf("nil recovery task pruning context") }
	if maxRecords < 0 { return 0, fmt.Errorf("maximum terminal record count must not be negative") }
	if maxAge < 0 { return 0, fmt.Errorf("maximum terminal record age must not be negative") }
	if err := ctx.Err(); err != nil { return 0, err }
	deleter, ok := s.store.(ResourceRecoveryTaskDeleter)
	if !ok { return 0, fmt.Errorf("recovery task store does not support terminal-history deletion") }
	records, err := s.store.List(ctx)
	if err != nil { return 0, fmt.Errorf("list recovery task history for pruning: %w", err) }
	// Keep terminal prerequisites while any unfinished task still refers to
	// them; otherwise retention could turn a valid dependency into a missing one.
	protectedDependencies := make(map[string]struct{})
	for _, record := range records {
		if record.State == ResourceRecoveryTaskPending || record.State == ResourceRecoveryTaskRunning {
			for _, dependencyID := range record.DependsOn { protectedDependencies[dependencyID] = struct{}{} }
		}
	}
	terminal := make([]ResourceRecoveryTaskRecord, 0, len(records))
	for _, record := range records {
		switch record.State {
		case ResourceRecoveryTaskSucceeded, ResourceRecoveryTaskFailed,
			ResourceRecoveryTaskCanceled, ResourceRecoveryTaskTimedOut:
			if _, protected := protectedDependencies[record.ID]; !protected { terminal = append(terminal, record) }
		}
	}
	sort.Slice(terminal, func(i, j int) bool {
		left, right := terminal[i].UpdatedAt, terminal[j].UpdatedAt
		if left.IsZero() { left = terminal[i].CreatedAt }
		if right.IsZero() { right = terminal[j].CreatedAt }
		if left.Equal(right) { return terminal[i].ID < terminal[j].ID }
		return left.After(right)
	})
	now := time.Now()
	deleted, retained := 0, 0
	for _, record := range terminal {
		if err := ctx.Err(); err != nil { return deleted, err }
		updated := record.UpdatedAt
		if updated.IsZero() { updated = record.CreatedAt }
		expired := maxAge > 0 && !updated.IsZero() && now.Sub(updated) > maxAge
		overLimit := maxRecords > 0 && retained >= maxRecords
		if !expired && !overLimit {
			retained++
			continue
		}
		if err := deleter.Delete(ctx, record.ID); err != nil {
			return deleted, fmt.Errorf("delete terminal recovery task %q: %w", record.ID, err)
		}
		deleted++
	}
	return deleted, nil
}

// Stats returns current queue, worker, and outcome counters.
func (s *ResourceRecoveryScheduler) Stats() ResourceRecoverySchedulerStats {
	if s == nil { return ResourceRecoverySchedulerStats{} }
	s.mu.Lock()
	defer s.mu.Unlock()
	poolQueued := make(map[string]int)
	for _, task := range s.queue { poolQueued[task.pool]++ }
	poolRunning := make(map[string]int, len(s.runningByPool))
	for pool, count := range s.runningByPool { poolRunning[pool] = count }
	return ResourceRecoverySchedulerStats{
		Queued: len(s.queue), Running: s.running, PoolRunning: poolRunning, PoolQueued: poolQueued, Succeeded: s.succeeded,
		Failed: s.failed, Canceled: s.canceled, TimedOut: s.timedOut, Attempts: s.attempts,
		TotalQueueWait: s.totalQueueWait, TotalExecutionTime: s.totalExecutionTime,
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
		s.queueChanged.Broadcast()
		s.mu.Unlock()
	})
	select {
	case <-s.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
