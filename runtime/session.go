package runtime

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/semantic"
)

// EvaluationSession is an immutable execution version of one M program.
// It owns snapshots of the syntax tree and host lexical environment while
// sharing one memoizing result thunk between callers. Create a new session
// when source or host bindings change; existing sessions remain valid for
// evaluations already in flight.
type EvaluationSession struct {
	mu                        sync.RWMutex
	executionGate             chan struct{}
	lifecycle                 atomic.Uint32
	resourceMu                sync.Mutex
	resources                 map[uint64]sessionResource
	resourceOrder             []uint64
	nextResourceID            uint64
	cleanupReport             SessionCleanupReport
	failedCleanups             map[uint64]sessionResource
	resourceEvents             []SessionResourceEvent
	resourceEventSequence      uint64
	resourceStats              SessionResourceStats
	revision                  uint64
	evaluator                 *Evaluator
	program                   *ast.Program
	environment               *Environment
	hostEnvironmentFingerprint string
	result                    *Thunk
	memberValues              map[semantic.MemberIdentity]Value
	memberThunks              map[semantic.MemberIdentity]*Thunk
	// memberCacheExcluded hides values produced by an incremental SCC until
	// the scheduler commits the whole step. It also prevents partial SCC
	// successes from leaking into descendant-session cache snapshots.
	memberCacheExcluded       map[semantic.MemberIdentity]struct{}
	dependencyGraph           *semantic.DependencyGraph
	dependencyComponents      int
	memberStatusOrder         []semantic.MemberIdentity
	cacheHistory              []memberValueCacheVersion
	cacheHistorySummary       []EvaluationSessionCacheHistoryEntry
	cacheHistoryEntries       int
	cacheHistoryEstimatedBytes uint64
	cacheHistoryLimit         int
	cacheInheritanceReport    MemberValueCacheRetentionReport
	cacheHistoryEvictedVersions int
	cacheHistoryEvictedEntries int
	cacheHistoryEvictedBytes   uint64
	evaluationCalls           atomic.Uint64
	evaluationFailures        atomic.Uint64
}

// memberValueCacheVersion is an immutable, bounded ancestor snapshot used
// when the immediate parent no longer contains a reusable value (for example,
// after an edit is reverted). Cache contents are detached from the source session.
type memberValueCacheVersion struct {
	revision uint64
	graph    *semantic.DependencyGraph
	cache    *MemberValueCache
	stats    MemberValueCacheStats
}


type SessionResourceState uint8

const (
	SessionResourceRegistered SessionResourceState = iota
	SessionResourceReleasing
	SessionResourceReleased
	SessionResourceFailed
)

type SessionResourceCleanupResult struct {
	ID       uint64
	Name     string
	State    SessionResourceState
	Duration time.Duration
	Err      error
}

type SessionCleanupReport struct {
	StartedAt time.Time
	FinishedAt time.Time
	Resources []SessionResourceCleanupResult
}
type SessionResourceEventKind uint8

const (
	SessionResourceEventRegistered SessionResourceEventKind = iota
	SessionResourceEventUnregistered
	SessionResourceEventReleaseStarted
	SessionResourceEventReleaseSucceeded
	SessionResourceEventReleaseFailed
	SessionResourceEventRetryStarted
	SessionResourceEventRetrySucceeded
	SessionResourceEventRetryFailed
)

type SessionResourceEvent struct {
	Sequence uint64
	ResourceID uint64
	Name string
	Kind SessionResourceEventKind
	At time.Time
	Duration time.Duration
	Err error
}

type SessionResourceStats struct {
	EventsTotal uint64
	EventsDropped uint64
	Registered uint64
	Unregistered uint64
	ReleaseAttempts uint64
	ReleaseSucceeded uint64
	ReleaseFailed uint64
	RetryAttempts uint64
	RetrySucceeded uint64
	RetryFailed uint64
}

const maxSessionResourceEvents = 4096


type sessionResource struct {
	name         string
	cleanup      func() error
	cleanupWithContext func(context.Context) error
	dependencies map[uint64]struct{}
	state        SessionResourceState
	id           uint64
}

// SessionResourceHandle identifies one cleanup resource within its owning
// EvaluationSession. Handles cannot be transferred between sessions.
type SessionResourceHandle struct {
	session *EvaluationSession
	id      uint64
}

// ID returns the stable identifier used in cleanup reports and retry calls.
func (h *SessionResourceHandle) ID() uint64 {
	if h == nil {
		return 0
	}
	return h.id
}

var ErrSessionResourceReleased = fmt.Errorf("M session resource has been released")
var ErrSessionSharedResourceReleasing = fmt.Errorf("M shared resource release is already in progress")

// SessionSharedResource is a reference-counted resource whose lifetime may
// span multiple EvaluationSessions. The creating session owns the initial
// reference; each successful ShareTo call adds one independently released
// reference to the target session.
type SessionSharedResource struct {
	mu sync.Mutex
	refs int
	holders map[*EvaluationSession]int
	released bool
	releasing bool
	failed bool
	cleanup func() error
	cleanupWithContext func(context.Context) error
}

type SessionSharedResourceStats struct {
	References int
	Holders int
	Released bool
	Releasing bool
	Failed bool
}

// Stats returns a point-in-time snapshot of shared-resource ownership.
func (r *SessionSharedResource) Stats() SessionSharedResourceStats {
	if r == nil {
		return SessionSharedResourceStats{}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return SessionSharedResourceStats{
		References: r.refs, Holders: len(r.holders), Released: r.released,
		Releasing: r.releasing, Failed: r.failed,
	}
}

// RetryCleanup retries the underlying release after the final holder's
// cleanup failed. It never repeats a successful release.
func (r *SessionSharedResource) RetryCleanup() error {
	return r.RetryCleanupContext(context.Background())
}

// RetryCleanupContext retries a failed final release with caller-controlled
// cancellation and deadlines. A nil or canceled context is rejected before
// the resource enters the releasing state.
func (r *SessionSharedResource) RetryCleanupContext(ctx context.Context) error {
	if r == nil {
		return nil
	}
	if ctx == nil {
		return fmt.Errorf("nil shared resource cleanup context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	if r.released {
		r.mu.Unlock()
		return nil
	}
	if r.refs != 0 || !r.failed || r.releasing {
		r.mu.Unlock()
		return fmt.Errorf("shared resource is not in a retryable failed state")
	}
	r.releasing = true
	cleanup, cleanupWithContext := r.cleanup, r.cleanupWithContext
	r.mu.Unlock()

	var err error
	if cleanupWithContext != nil {
		err = runSessionContextCleanup(ctx, cleanupWithContext)
	} else {
		err = runSessionCleanup(cleanup)
	}
	r.mu.Lock()
	r.releasing = false
	if err != nil {
		r.failed = true
	} else {
		r.failed = false
		r.released = true
	}
	r.mu.Unlock()
	return err
}

func (r *SessionSharedResource) releaseFor(holder *EvaluationSession) error {
	return r.releaseForContext(context.Background(), holder)
}

func (r *SessionSharedResource) releaseForContext(ctx context.Context, holder *EvaluationSession) error {
	if r == nil || holder == nil {
		return nil
	}
	if ctx == nil {
		return fmt.Errorf("nil shared resource cleanup context")
	}
	r.mu.Lock()
	if r.released {
		r.mu.Unlock()
		return nil
	}
	if r.holders[holder] == 0 {
		retryable := r.refs == 0 && r.failed
		r.mu.Unlock()
		if retryable {
			return r.RetryCleanupContext(ctx)
		}
		return nil
	}
	if r.holders[holder] == 1 {
		delete(r.holders, holder)
	} else {
		r.holders[holder]--
	}
	r.refs--
	if r.refs > 0 {
		r.mu.Unlock()
		return nil
	}
	if r.releasing {
		r.mu.Unlock()
		return ErrSessionSharedResourceReleasing
	}
	r.releasing = true
	cleanup, cleanupWithContext := r.cleanup, r.cleanupWithContext
	r.mu.Unlock()

	var err error
	if cleanupWithContext != nil {
		err = runSessionContextCleanup(ctx, cleanupWithContext)
	} else {
		err = runSessionCleanup(cleanup)
	}
	r.mu.Lock()
	r.releasing = false
	if err != nil {
		r.failed = true
	} else {
		r.failed = false
		r.released = true
	}
	r.mu.Unlock()
	return err
}

// ShareTo attaches one reference to target. The source session must still be
// Open; target registration is atomic with respect to target.Close. The
// returned unregister function also relinquishes the shared reference.
func (s *EvaluationSession) ShareTo(target *EvaluationSession, resource *SessionSharedResource, name string) (func(), error) {
	if s == nil || target == nil || resource == nil {
		return nil, fmt.Errorf("source session, target session, and shared resource are required")
	}
	if s == target {
		return nil, fmt.Errorf("cannot share a session resource with the same session")
	}
	s.resourceMu.Lock()
	if state := s.State(); state != EvaluationSessionOpen {
		s.resourceMu.Unlock()
		if state == EvaluationSessionClosed {
			return nil, ErrEvaluationSessionClosed
		}
		return nil, ErrEvaluationSessionClosing
	}
	resource.mu.Lock()
	if resource.released || resource.refs <= 0 {
		resource.mu.Unlock()
		s.resourceMu.Unlock()
		return nil, ErrSessionResourceReleased
	}
	if resource.holders[s] == 0 {
		resource.mu.Unlock()
		s.resourceMu.Unlock()
		return nil, fmt.Errorf("source session does not hold this shared resource")
	}
	resource.refs++
	resource.holders[target]++
	resource.mu.Unlock()
	s.resourceMu.Unlock()

	var once sync.Once
	release := func(ctx context.Context) (releaseErr error) {
		once.Do(func() { releaseErr = resource.releaseForContext(ctx, target) })
		return releaseErr
	}
	_, unregister, err := target.RegisterCleanupContextResource(name, func(ctx context.Context) error {
		return release(ctx)
	})
	if err != nil {
		_ = release(context.Background())
		return nil, err
	}
	return func() {
		unregister()
		_ = release(context.Background())
	}, nil
}

// RegisterSharedResource registers a resource owned by this session and
// returns a lease that may be explicitly shared with descendant sessions.
// The underlying cleanup runs only after the owner and all borrowers release.
func (s *EvaluationSession) RegisterSharedResource(name string, cleanup func() error) (*SessionSharedResource, error) {
	if cleanup == nil {
		return nil, fmt.Errorf("nil session cleanup callback")
	}
	return s.registerSharedResource(name, cleanup, nil)
}

// RegisterSharedResourceContext registers a shared resource whose final
// cleanup callback receives the session's Close context and can honor its
// cancellation or deadline.
func (s *EvaluationSession) RegisterSharedResourceContext(name string, cleanup func(context.Context) error) (*SessionSharedResource, error) {
	if cleanup == nil {
		return nil, fmt.Errorf("nil session cleanup callback")
	}
	return s.registerSharedResource(name, nil, cleanup)
}

func (s *EvaluationSession) registerSharedResource(name string, cleanup func() error, cleanupWithContext func(context.Context) error) (*SessionSharedResource, error) {
	if s == nil {
		return nil, fmt.Errorf("nil M evaluation session")
	}
	resource := &SessionSharedResource{
		refs: 1, holders: map[*EvaluationSession]int{s: 1},
		cleanup: cleanup, cleanupWithContext: cleanupWithContext,
	}
	if _, _, err := s.RegisterCleanupContextResource(name, func(ctx context.Context) error {
		return resource.releaseForContext(ctx, s)
	}); err != nil {
		return nil, err
	}
	return resource, nil
}

type SessionCleanupError struct {
	Failures []error
}

func (e *SessionCleanupError) Error() string {
	if e == nil || len(e.Failures) == 0 {
		return "M evaluation session cleanup failed"
	}
	return fmt.Sprintf("M evaluation session cleanup failed (%d resource(s)): %v", len(e.Failures), e.Failures[0])
}

func (e *SessionCleanupError) Unwrap() []error {
	if e == nil {
		return nil
	}
	return e.Failures
}

// RegisterCleanup registers a resource release callback. Callbacks execute
// once in reverse registration order when no dependency constraints apply.
func (s *EvaluationSession) RegisterCleanup(name string, cleanup func() error) (func(), error) {
	_, unregister, err := s.RegisterCleanupResource(name, cleanup)
	return unregister, err
}

// RegisterCleanupResource registers a cleanup and returns its session-bound
// handle together with an idempotent unregister function.
func (s *EvaluationSession) RegisterCleanupResource(name string, cleanup func() error) (*SessionResourceHandle, func(), error) {
	if s == nil {
		return nil, nil, fmt.Errorf("nil M evaluation session")
	}
	if cleanup == nil {
		return nil, nil, fmt.Errorf("nil session cleanup callback")
	}
	s.resourceMu.Lock()
	if state := s.State(); state != EvaluationSessionOpen {
		s.resourceMu.Unlock()
		if state == EvaluationSessionClosed {
			return nil, nil, ErrEvaluationSessionClosed
		}
		return nil, nil, ErrEvaluationSessionClosing
	}
	s.nextResourceID++
	id := s.nextResourceID
	if s.resources == nil {
		s.resources = make(map[uint64]sessionResource)
	}
	s.resources[id] = sessionResource{id: id, name: name, cleanup: cleanup, dependencies: make(map[uint64]struct{}), state: SessionResourceRegistered}
	s.resourceOrder = append(s.resourceOrder, id)
	s.recordResourceEventLocked(SessionResourceEvent{ResourceID: id, Name: name, Kind: SessionResourceEventRegistered})
	s.resourceMu.Unlock()

	var once sync.Once
	unregister := func() {
		once.Do(func() {
			s.resourceMu.Lock()
			if resource, ok := s.resources[id]; ok {
				delete(s.resources, id)
				s.recordResourceEventLocked(SessionResourceEvent{ResourceID: id, Name: resource.name, Kind: SessionResourceEventUnregistered})
			}
			s.resourceMu.Unlock()
		})
	}
	return &SessionResourceHandle{session: s, id: id}, unregister, nil
}

// RegisterCleanupContextResource registers a cooperative, context-aware
// cleanup callback. Unlike legacy callbacks, it can honor Close's deadline.
func (s *EvaluationSession) RegisterCleanupContextResource(name string, cleanup func(context.Context) error) (*SessionResourceHandle, func(), error) {
	if s == nil {
		return nil, nil, fmt.Errorf("nil M evaluation session")
	}
	if cleanup == nil {
		return nil, nil, fmt.Errorf("nil session cleanup callback")
	}
	s.resourceMu.Lock()
	if state := s.State(); state != EvaluationSessionOpen {
		s.resourceMu.Unlock()
		if state == EvaluationSessionClosed {
			return nil, nil, ErrEvaluationSessionClosed
		}
		return nil, nil, ErrEvaluationSessionClosing
	}
	s.nextResourceID++
	id := s.nextResourceID
	if s.resources == nil {
		s.resources = make(map[uint64]sessionResource)
	}
	s.resources[id] = sessionResource{id: id, name: name, cleanupWithContext: cleanup, dependencies: make(map[uint64]struct{}), state: SessionResourceRegistered}
	s.resourceOrder = append(s.resourceOrder, id)
	s.recordResourceEventLocked(SessionResourceEvent{ResourceID: id, Name: name, Kind: SessionResourceEventRegistered})
	s.resourceMu.Unlock()
	var once sync.Once
	unregister := func() {
		once.Do(func() {
			s.resourceMu.Lock()
			if resource, ok := s.resources[id]; ok {
				delete(s.resources, id)
				s.recordResourceEventLocked(SessionResourceEvent{ResourceID: id, Name: resource.name, Kind: SessionResourceEventUnregistered})
			}
			s.resourceMu.Unlock()
		})
	}
	return &SessionResourceHandle{session: s, id: id}, unregister, nil
}

// recordResourceEventLocked appends a bounded event history. Caller must hold resourceMu.
func (s *EvaluationSession) recordResourceEventLocked(event SessionResourceEvent) {
	s.resourceEventSequence++
	event.Sequence = s.resourceEventSequence
	event.At = time.Now()
	s.resourceStats.EventsTotal++
	switch event.Kind {
	case SessionResourceEventRegistered:
		s.resourceStats.Registered++
	case SessionResourceEventUnregistered:
		s.resourceStats.Unregistered++
	case SessionResourceEventReleaseStarted:
		s.resourceStats.ReleaseAttempts++
	case SessionResourceEventReleaseSucceeded:
		s.resourceStats.ReleaseSucceeded++
	case SessionResourceEventReleaseFailed:
		s.resourceStats.ReleaseFailed++
	case SessionResourceEventRetryStarted:
		s.resourceStats.RetryAttempts++
	case SessionResourceEventRetrySucceeded:
		s.resourceStats.RetrySucceeded++
	case SessionResourceEventRetryFailed:
		s.resourceStats.RetryFailed++
	}
	if len(s.resourceEvents) == maxSessionResourceEvents {
		copy(s.resourceEvents, s.resourceEvents[1:])
		s.resourceEvents = s.resourceEvents[:len(s.resourceEvents)-1]
		s.resourceStats.EventsDropped++
	}
	s.resourceEvents = append(s.resourceEvents, event)
}

// ResourceEvents returns retained lifecycle events, optionally filtered by ID.
// A zero ID returns all resources. The returned slice is detached from the session.
func (s *EvaluationSession) ResourceEvents(id uint64) []SessionResourceEvent {
	if s == nil { return nil }
	s.resourceMu.Lock()
	defer s.resourceMu.Unlock()
	events := make([]SessionResourceEvent, 0, len(s.resourceEvents))
	for _, event := range s.resourceEvents {
		if id == 0 || event.ResourceID == id { events = append(events, event) }
	}
	return events
}

// ResourceStats returns a consistent snapshot of resource lifecycle counters.
func (s *EvaluationSession) ResourceStats() SessionResourceStats {
	if s == nil { return SessionResourceStats{} }
	s.resourceMu.Lock()
	defer s.resourceMu.Unlock()
	return s.resourceStats
}

// RetryFailedCleanup retries one failed session cleanup by its stable resource ID.
// It is available only after Close has completed. Successful resources are never
// retried, and concurrent attempts for the same ID are rejected. Context-aware
// callbacks receive a background context; use RetryFailedCleanupContext to bound them.
func (s *EvaluationSession) RetryFailedCleanup(id uint64) error {
	return s.RetryFailedCleanupContext(context.Background(), id)
}

// RetryFailedCleanupContext retries one failed cleanup with caller-controlled
// cancellation and deadlines. A nil or already-canceled context is rejected
// before the failed resource is claimed, leaving it available for a later retry.
// Legacy callbacks cannot be interrupted; context-aware callbacks receive ctx.
func (s *EvaluationSession) RetryFailedCleanupContext(ctx context.Context, id uint64) error {
	if s == nil {
		return fmt.Errorf("nil M evaluation session")
	}
	if ctx == nil {
		return fmt.Errorf("nil cleanup retry context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.State() != EvaluationSessionClosed {
		return fmt.Errorf("session cleanup can only be retried after Close completes")
	}
	s.resourceMu.Lock()
	resource, ok := s.failedCleanups[id]
	if !ok {
		s.resourceMu.Unlock()
		return fmt.Errorf("no failed cleanup registered for resource %d", id)
	}
	delete(s.failedCleanups, id)
	s.recordResourceEventLocked(SessionResourceEvent{ResourceID: id, Name: resource.name, Kind: SessionResourceEventRetryStarted})
	for i := range s.cleanupReport.Resources {
		if s.cleanupReport.Resources[i].ID == id {
			s.cleanupReport.Resources[i].State = SessionResourceReleasing
			break
		}
	}
	s.resourceMu.Unlock()

	started := time.Now()
	var err error
	if resource.cleanupWithContext != nil {
		err = runSessionContextCleanup(ctx, resource.cleanupWithContext)
	} else {
		err = runSessionCleanup(resource.cleanup)
	}
	s.resourceMu.Lock()
	defer s.resourceMu.Unlock()
	for i := range s.cleanupReport.Resources {
		result := &s.cleanupReport.Resources[i]
		if result.ID != id {
			continue
		}
		result.Duration += time.Since(started)
		if err == nil {
			result.State = SessionResourceReleased
			result.Err = nil
			s.recordResourceEventLocked(SessionResourceEvent{ResourceID: id, Name: resource.name, Kind: SessionResourceEventRetrySucceeded, Duration: time.Since(started)})
		} else {
			result.State = SessionResourceFailed
			result.Err = err
			s.failedCleanups[id] = resource
			s.recordResourceEventLocked(SessionResourceEvent{ResourceID: id, Name: resource.name, Kind: SessionResourceEventRetryFailed, Duration: time.Since(started), Err: err})
		}
		break
	}
	return err
}

// CleanupReport returns a detached snapshot of the most recent close report.
func (s *EvaluationSession) CleanupReport() SessionCleanupReport {
	if s == nil {
		return SessionCleanupReport{}
	}
	s.resourceMu.Lock()
	defer s.resourceMu.Unlock()
	report := s.cleanupReport
	report.Resources = append([]SessionResourceCleanupResult(nil), report.Resources...)
	return report
}

// AddCleanupDependency declares that resource must be released before
// dependency. Both handles must belong to this open session. A cycle is
// rejected without changing the graph.
func (s *EvaluationSession) AddCleanupDependency(resource, dependency *SessionResourceHandle) error {
	if s == nil || resource == nil || dependency == nil {
		return fmt.Errorf("session and both resource handles are required")
	}
	if resource.session != s || dependency.session != s {
		return fmt.Errorf("cleanup dependency handles must belong to this session")
	}
	if resource.id == dependency.id {
		return fmt.Errorf("cleanup resource cannot depend on itself")
	}
	s.resourceMu.Lock()
	defer s.resourceMu.Unlock()
	if state := s.State(); state != EvaluationSessionOpen {
		if state == EvaluationSessionClosed {
			return ErrEvaluationSessionClosed
		}
		return ErrEvaluationSessionClosing
	}
	entry, ok := s.resources[resource.id]
	if !ok {
		return fmt.Errorf("cleanup resource %d is not registered", resource.id)
	}
	if _, ok := s.resources[dependency.id]; !ok {
		return fmt.Errorf("cleanup dependency %d is not registered", dependency.id)
	}
	if _, exists := entry.dependencies[dependency.id]; exists {
		return nil
	}
	entry.dependencies[dependency.id] = struct{}{}
	s.resources[resource.id] = entry
	if _, cycle := s.cleanupOrderLocked(); cycle != nil {
		delete(entry.dependencies, dependency.id)
		s.resources[resource.id] = entry
		return fmt.Errorf("cleanup dependency would create a cycle: %w", cycle)
	}
	return nil
}

func runSessionContextCleanup(ctx context.Context, cleanup func(context.Context) error) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("cleanup callback panicked: %v", recovered)
		}
	}()
	return cleanup(ctx)
}

func runSessionCleanup(cleanup func() error) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("cleanup callback panicked: %v", recovered)
		}
	}()
	return cleanup()
}

func (s *EvaluationSession) cleanupOrderLocked() ([]uint64, error) {
	indegree := make(map[uint64]int, len(s.resources))
	for id := range s.resources {
		indegree[id] = 0
	}
	for _, resource := range s.resources {
		for dependencyID := range resource.dependencies {
			if _, exists := s.resources[dependencyID]; exists {
				indegree[dependencyID]++
			}
		}
	}

	order := make([]uint64, 0, len(s.resources))
	processed := make(map[uint64]struct{}, len(s.resources))
	for len(order) < len(s.resources) {
		var next uint64
		found := false
		// Prefer the most recently registered resource among currently
		// unblocked nodes, preserving LIFO when the graph has no edges.
		for i := len(s.resourceOrder) - 1; i >= 0; i-- {
			id := s.resourceOrder[i]
			if _, exists := s.resources[id]; !exists {
				continue
			}
			if _, done := processed[id]; done {
				continue
			}
			if indegree[id] == 0 {
				next, found = id, true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("cycle detected in session cleanup dependencies")
		}
		processed[next] = struct{}{}
		order = append(order, next)
		resource := s.resources[next]
		for dependencyID := range resource.dependencies {
			if _, exists := indegree[dependencyID]; exists {
				indegree[dependencyID]--
			}
		}
	}
	return order, nil
}

func (s *EvaluationSession) takeCleanupCallbacks() []sessionResource {
	s.resourceMu.Lock()
	defer s.resourceMu.Unlock()
	order, err := s.cleanupOrderLocked()
	if err != nil {
		// Registration APIs prevent cycles; keep a safe LIFO fallback if the
		// registry is ever corrupted rather than skipping resource release.
		order = append(order[:0], s.resourceOrder...)
		for left, right := 0, len(order)-1; left < right; left, right = left+1, right-1 {
			order[left], order[right] = order[right], order[left]
		}
	}
	callbacks := make([]sessionResource, 0, len(order))
	for _, id := range order {
		if resource, ok := s.resources[id]; ok {
			callbacks = append(callbacks, resource)
		}
	}
	s.resources = nil
	s.resourceOrder = nil
	return callbacks
}

const maxMemberValueCacheHistory = 8

// EvaluationSessionOptions controls bounded state retained by an incremental
// evaluation session. A zero MaxCacheHistoryVersions disables ancestor history;
// negative values are rejected. The default for existing constructors is 8.
type EvaluationSessionOptions struct {
	MaxCacheHistoryVersions int
}



var (
	ErrEvaluationSessionClosed  = fmt.Errorf("M evaluation session is closed")
	ErrEvaluationSessionClosing = fmt.Errorf("M evaluation session is closing")
)

type EvaluationSessionState uint32

const (
	EvaluationSessionOpen EvaluationSessionState = iota
	EvaluationSessionClosing
	EvaluationSessionClosed
)

// State returns the current lifecycle state without waiting for execution.
func (s *EvaluationSession) State() EvaluationSessionState {
	if s == nil {
		return EvaluationSessionClosed
	}
	return EvaluationSessionState(s.lifecycle.Load())
}

// Close prevents new execution and waits for the current owner to leave the
// session. If ctx expires, the close is aborted and the session becomes open
// again; the active execution is never interrupted by Close itself.
func (s *EvaluationSession) Close(ctx context.Context) error {
	if s == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !s.lifecycle.CompareAndSwap(uint32(EvaluationSessionOpen), uint32(EvaluationSessionClosing)) {
		switch s.State() {
		case EvaluationSessionClosed:
			return nil
		default:
			return ErrEvaluationSessionClosing
		}
	}
	select {
	case <-ctx.Done():
		s.lifecycle.CompareAndSwap(uint32(EvaluationSessionClosing), uint32(EvaluationSessionOpen))
		return ctx.Err()
	case <-s.executionGate:
	}
	// Cancellation may race with token delivery. In that case abort the close
	// and return ownership rather than publishing Closed.
	if err := ctx.Err(); err != nil {
		s.lifecycle.CompareAndSwap(uint32(EvaluationSessionClosing), uint32(EvaluationSessionOpen))
		s.executionGate <- struct{}{}
		return err
	}
	// We own the execution gate, so no execution can still be mutating the
	// session. Publish Closed before returning the token to queued callers.
	callbacks := s.takeCleanupCallbacks()
	report := SessionCleanupReport{StartedAt: time.Now(), Resources: make([]SessionResourceCleanupResult, 0, len(callbacks))}
	failures := make([]error, 0)
	for _, resource := range callbacks {
		started := time.Now()
		s.resourceMu.Lock()
		s.recordResourceEventLocked(SessionResourceEvent{ResourceID: resource.id, Name: resource.name, Kind: SessionResourceEventReleaseStarted})
		s.resourceMu.Unlock()
		resource.state = SessionResourceReleasing
		var cleanupErr error
		if resource.cleanupWithContext != nil {
			cleanupErr = runSessionContextCleanup(ctx, resource.cleanupWithContext)
		} else {
			cleanupErr = runSessionCleanup(resource.cleanup)
		}
		state := SessionResourceReleased
		if cleanupErr != nil {
			state = SessionResourceFailed
			if resource.name != "" {
				failures = append(failures, fmt.Errorf("%s: %w", resource.name, cleanupErr))
			} else {
				failures = append(failures, cleanupErr)
			}
		}
		result := SessionResourceCleanupResult{
			ID: resource.id, Name: resource.name, State: state, Duration: time.Since(started), Err: cleanupErr,
		}
		report.Resources = append(report.Resources, result)
		s.resourceMu.Lock()
		eventKind := SessionResourceEventReleaseSucceeded
		if cleanupErr != nil { eventKind = SessionResourceEventReleaseFailed }
		s.recordResourceEventLocked(SessionResourceEvent{ResourceID: resource.id, Name: resource.name, Kind: eventKind, Duration: result.Duration, Err: cleanupErr})
		s.resourceMu.Unlock()
		if cleanupErr != nil {
			s.resourceMu.Lock()
			if s.failedCleanups == nil {
				s.failedCleanups = make(map[uint64]sessionResource)
			}
			s.failedCleanups[resource.id] = resource
			s.resourceMu.Unlock()
		}
	}
	report.FinishedAt = time.Now()
	s.resourceMu.Lock()
	s.cleanupReport = report
	s.resourceMu.Unlock()
	s.lifecycle.Store(uint32(EvaluationSessionClosed))
	s.executionGate <- struct{}{}
	if len(failures) != 0 {
		return &SessionCleanupError{Failures: failures}
	}
	return nil
}

// acquireExecution serializes mutations of one session while allowing callers
// to abandon the wait when their request context is canceled.
func (s *EvaluationSession) acquireExecution(ctx context.Context) (func(), error) {
	if s == nil {
		return nil, fmt.Errorf("nil M evaluation session")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if state := s.State(); state != EvaluationSessionOpen {
		if state == EvaluationSessionClosed {
			return nil, ErrEvaluationSessionClosed
		}
		return nil, ErrEvaluationSessionClosing
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-s.executionGate:
	}
	// Prefer cancellation if it raced with ownership acquisition. Returning
	// the token keeps the session available to the next caller.
	if err := ctx.Err(); err != nil {
		s.executionGate <- struct{}{}
		return nil, err
	}
	if state := s.State(); state != EvaluationSessionOpen {
		s.executionGate <- struct{}{}
		if state == EvaluationSessionClosed {
			return nil, ErrEvaluationSessionClosed
		}
		return nil, ErrEvaluationSessionClosing
	}
	return func() { s.executionGate <- struct{}{} }, nil
}

// EvaluationStatus reports the lifecycle state of the session's top-level
// memoized evaluation. It is a non-forcing snapshot: querying status never
// starts or waits for evaluation.
func (s *EvaluationSession) EvaluationStatus() ThunkStatus {
	if s == nil || s.result == nil {
		return ThunkFailed
	}
	return s.result.Status()
}

// MemberEvaluationStatus is a detached snapshot of one section member's
// lazy evaluation lifecycle. Reused is true when the value was seeded from a
// compatible prior-session cache and therefore has no member thunk to force.
type MemberEvaluationStatus struct {
	Identity semantic.MemberIdentity
	State    ThunkStatus
	Reused   bool
}

// MemberStatuses returns members in dependency-first SCC order. It is a
// non-forcing snapshot: pending members remain pending and no thunk is run.
func (s *EvaluationSession) MemberStatuses() []MemberEvaluationStatus {
	if s == nil || s.dependencyGraph == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	statuses := make([]MemberEvaluationStatus, 0, len(s.memberStatusOrder))
	for _, identity := range s.memberStatusOrder {
		if _, reused := s.memberValues[identity]; reused {
			statuses = append(statuses, MemberEvaluationStatus{Identity: identity, State: ThunkCompleted, Reused: true})
			continue
		}
		thunk := s.memberThunks[identity]
		if thunk == nil {
			// A member thunk is allocated only when evaluation first
			// reaches that member. Before then, the member is pending,
			// not absent from the session's lifecycle snapshot.
			statuses = append(statuses, MemberEvaluationStatus{Identity: identity, State: ThunkPending})
			continue
		}
		statuses = append(statuses, MemberEvaluationStatus{Identity: identity, State: thunk.Status()})
	}
	return statuses
}

// EvaluationSessionStats is a point-in-time, read-only view of session reuse
// and evaluation activity. CompletedMembers counts successfully completed
// scalar member values; it never forces pending members.
type EvaluationSessionStats struct {
	Revision                 uint64
	TotalMembers             int
	DependencyComponents     int
	ReusedMembers            int
	CompletedMembers         int
	EvaluationCalls          uint64
	EvaluationFailures       uint64
	CacheHistoryVersions     int
	CacheHistoryEntries      int
	CacheHistoryEstimatedBytes uint64
	CacheCandidatesExamined    int
	CacheEligibleValues        int
	CacheReusedValues          int
	CacheInvalidatedValues     int
	CacheEnvironmentRejected   int
	CacheHistoryEvictedVersions int
	CacheHistoryEvictedEntries int
	CacheHistoryEvictedBytes   uint64
	// CacheReuseRate is the fraction of current section members seeded from a
	// compatible prior cache. It is zero when the program has no members.
	CacheReuseRate float64
	// MemberCompletionRate is the fraction of current section members whose
	// values are already completed (reused or evaluated) at snapshot time.
	MemberCompletionRate float64
}

// Stats returns a consistent snapshot of session counters and completed member
// state. It does not trigger evaluation or mutate cached values.
func (s *EvaluationSession) Stats() EvaluationSessionStats {
	if s == nil {
		return EvaluationSessionStats{}
	}
	stats := EvaluationSessionStats{
		Revision: s.revision,
		EvaluationCalls: s.evaluationCalls.Load(),
		EvaluationFailures: s.evaluationFailures.Load(),
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.dependencyGraph != nil {
		stats.TotalMembers = len(s.memberStatusOrder)
		stats.DependencyComponents = s.dependencyComponents
		for _, identity := range s.memberStatusOrder {
			if _, excluded := s.memberCacheExcluded[identity]; excluded {
				continue
			}
			if _, reused := s.memberValues[identity]; reused {
				stats.ReusedMembers++
				stats.CompletedMembers++
				continue
			}
			if thunk := s.memberThunks[identity]; thunk != nil {
				if _, completed := thunk.CompletedValue(); completed {
					stats.CompletedMembers++
				}
			}
		}
	} else {
		// Expression-only sessions have no dependency graph or section members.
		// Preserve defensive accounting if a future caller supplies a cache
		// without a graph, but do not report a non-zero completion rate.
		stats.ReusedMembers = len(s.memberValues)
		stats.CompletedMembers = len(s.memberValues)
	}
	stats.CacheCandidatesExamined = s.cacheInheritanceReport.CandidatesExamined
	stats.CacheReusedValues = s.cacheInheritanceReport.Retained
	stats.CacheInvalidatedValues = s.cacheInheritanceReport.Invalidated
	stats.CacheEnvironmentRejected = s.cacheInheritanceReport.EnvironmentRejected
	for _, candidate := range s.cacheInheritanceReport.CandidateReports {
		stats.CacheEligibleValues += candidate.Retained
	}
	stats.CacheHistoryEvictedVersions = s.cacheHistoryEvictedVersions
	stats.CacheHistoryEvictedEntries = s.cacheHistoryEvictedEntries
	stats.CacheHistoryEvictedBytes = s.cacheHistoryEvictedBytes
	stats.CacheHistoryVersions = len(s.cacheHistorySummary)
	if stats.TotalMembers > 0 {
		stats.CacheReuseRate = float64(stats.ReusedMembers) / float64(stats.TotalMembers)
		stats.MemberCompletionRate = float64(stats.CompletedMembers) / float64(stats.TotalMembers)
	}
	stats.CacheHistoryEntries = s.cacheHistoryEntries
	stats.CacheHistoryEstimatedBytes = s.cacheHistoryEstimatedBytes
	return stats
}

// NewEvaluationSession creates an isolated execution version. The program
// and visible host bindings are snapshotted before the session is published.
// A nil evaluator selects the standard evaluator.
func NewEvaluationSession(evaluator *Evaluator, program *ast.Program, environment *Environment, revision uint64) (*EvaluationSession, error) {
	return NewEvaluationSessionWithMemberCache(evaluator, program, environment, revision, nil)
}

var ErrNilPreviousSession = fmt.Errorf("incremental evaluation requires a previous session")

// NewIncrementalEvaluationSession compares the previous and current programs,
// filters the previous Session's completed scalar values through the semantic
// invalidation closure, and creates the next immutable Session.
func NewIncrementalEvaluationSession(previous *EvaluationSession, program *ast.Program, environment *Environment, revision uint64) (*EvaluationSession, semantic.DependencyGraphDiff, error) {
	session, diff, _, err := NewIncrementalEvaluationSessionWithReport(previous, program, environment, revision)
	return session, diff, err
}

// NewIncrementalEvaluationSessionWithReport creates the next immutable
// execution version and returns diagnostics describing which completed scalar
// member values were eligible for inheritance. Environment fingerprint
// validation is still performed when the destination session snapshots cache.
func NewIncrementalEvaluationSessionWithReport(previous *EvaluationSession, program *ast.Program, environment *Environment, revision uint64) (*EvaluationSession, semantic.DependencyGraphDiff, MemberValueCacheRetentionReport, error) {
	limit := maxMemberValueCacheHistory
	if previous != nil {
		limit = previous.cacheHistoryLimit
	}
	return NewIncrementalEvaluationSessionWithOptions(previous, program, environment, revision, EvaluationSessionOptions{MaxCacheHistoryVersions: limit})
}

// NewIncrementalEvaluationSessionWithOptions creates an incremental session
// with an explicit ancestor-cache history bound. The option is inherited by
// descendants created through the legacy constructors.
func NewIncrementalEvaluationSessionWithOptions(previous *EvaluationSession, program *ast.Program, environment *Environment, revision uint64, options EvaluationSessionOptions) (*EvaluationSession, semantic.DependencyGraphDiff, MemberValueCacheRetentionReport, error) {
	if options.MaxCacheHistoryVersions < 0 {
		return nil, semantic.DependencyGraphDiff{}, MemberValueCacheRetentionReport{}, fmt.Errorf("maximum cache history versions cannot be negative: %d", options.MaxCacheHistoryVersions)
	}
	if previous == nil || previous.program == nil {
		return nil, semantic.DependencyGraphDiff{}, MemberValueCacheRetentionReport{}, ErrNilPreviousSession
	}
	if program == nil {
		return nil, semantic.DependencyGraphDiff{}, MemberValueCacheRetentionReport{}, fmt.Errorf("%w: nil M program", ErrProgramHasNoExpression)
	}
	if program.HasSyntaxErrors {
		return nil, semantic.DependencyGraphDiff{}, MemberValueCacheRetentionReport{}, ErrProgramHasSyntaxErrors
	}

	programSnapshot := ast.CloneProgram(program)
	currentGraph := semantic.BuildDependencyGraph(programSnapshot, semantic.Resolve(programSnapshot))
	environmentSnapshot := snapshotEnvironment(environment)

	previousGraph := previous.dependencyGraph
	if previousGraph == nil {
		previousGraph = semantic.BuildDependencyGraph(previous.program, semantic.Resolve(previous.program))
	}
	ancestorLimit := options.MaxCacheHistoryVersions
	if ancestorLimit > len(previous.cacheHistory) {
		ancestorLimit = len(previous.cacheHistory)
	}
	// Candidate selection never needs more ancestors than the configured
	// history bound. Size the temporary slice to that bound rather than the
	// parent's entire retained chain.
	candidates := make([]memberValueCacheVersion, 0, 1+ancestorLimit)
	candidates = append(candidates, memberValueCacheVersion{
		revision: previous.revision,
		graph:    previousGraph,
		cache:    previous.ExportCompletedMemberValues(),
	})
	candidates[0].stats = candidates[0].cache.Stats()
	candidates = append(candidates, previous.cacheHistory[:ancestorLimit]...)

	selectedCache := NewMemberValueCache()
	selectedCache.bindEnvironmentFingerprint(environmentSnapshot.Fingerprint())
	var selectedDiff semantic.DependencyGraphDiff
	var selectedReport MemberValueCacheRetentionReport
	var selectedCandidate bool
	var firstMismatchRevision uint64
	var firstMismatchDepth int

	for index, candidate := range candidates {
		if candidate.graph == nil || candidate.cache == nil {
			continue
		}
		selectedReport.CandidatesExamined++
		// Empty snapshots cannot contribute values. Avoid comparing their
		// dependency graph with the destination graph: that comparison walks
		// declarations and dependency edges but cannot affect cache selection.
		if candidate.cache.Len() == 0 {
			selectedReport.CandidateReports = append(selectedReport.CandidateReports, MemberValueCacheCandidateReport{
				Revision: candidate.revision,
				Depth: index,
				EnvironmentMatched: candidate.cache.MatchesEnvironment(environmentSnapshot),
			})
			continue
		}
		candidateDiff := semantic.CompareDependencyGraphs(candidate.graph, currentGraph)
		environmentMatched := candidate.cache.MatchesEnvironment(environmentSnapshot)
		candidate.cache.mu.RLock()
		beforeMerged := len(selectedCache.values)
		report := candidate.cache.retainUnchangedIntoLocked(
			candidateDiff, candidate.graph, currentGraph, selectedCache.values, environmentMatched,
		)
		candidate.cache.mu.RUnlock()
		candidateReport := MemberValueCacheCandidateReport{
			Revision: candidate.revision, Depth: index,
			PreviousValues: report.PreviousValues, Retained: report.Retained,
			Invalidated: report.Invalidated, MissingCurrent: report.MissingCurrent,
			Ambiguous: report.Ambiguous, MissingPrevious: report.MissingPrevious,
		}
		if !environmentMatched {
			candidateReport.EnvironmentRejected = report.Retained
			selectedReport.CandidateReports = append(selectedReport.CandidateReports, candidateReport)
			selectedReport.PreviousValues += report.PreviousValues
			selectedReport.Invalidated += report.Invalidated
			selectedReport.MissingCurrent += report.MissingCurrent
			selectedReport.Ambiguous += report.Ambiguous
			selectedReport.MissingPrevious += report.MissingPrevious
			selectedReport.EnvironmentRejected += report.Retained
			if firstMismatchRevision == 0 && report.Retained > 0 {
				firstMismatchRevision = candidate.revision
				firstMismatchDepth = index
				if !selectedCandidate {
					selectedDiff = candidateDiff
				}
			}
			continue
		}

		candidateReport.EnvironmentMatched = true
		selectedReport.EnvironmentMatched = true
		selectedReport.PreviousValues += report.PreviousValues
		selectedReport.Invalidated += report.Invalidated
		selectedReport.MissingCurrent += report.MissingCurrent
		selectedReport.Ambiguous += report.Ambiguous
		selectedReport.MissingPrevious += report.MissingPrevious
		candidateReport.Merged = len(selectedCache.values) - beforeMerged
		selectedReport.Retained += candidateReport.Merged
		if candidateReport.Merged > 0 && !selectedCandidate {
			selectedDiff = candidateDiff
			selectedReport.SourceRevision = candidate.revision
			selectedReport.InheritanceDepth = index
			selectedCandidate = true
		}
		selectedReport.CandidateReports = append(selectedReport.CandidateReports, candidateReport)
	}
	if !selectedCandidate && selectedReport.EnvironmentRejected > 0 {
		selectedReport.SourceRevision = firstMismatchRevision
		selectedReport.InheritanceDepth = firstMismatchDepth
	} else if !selectedCandidate {
		selectedDiff = semantic.CompareDependencyGraphs(previousGraph, currentGraph)
		selectedReport.SourceRevision = previous.revision
	}
	if err := selectedReport.Validate(); err != nil {
		return nil, selectedDiff, selectedReport, fmt.Errorf("cache inheritance report: %w", err)
	}

	session, err := newEvaluationSessionFromSnapshot(previous.evaluator, programSnapshot, environmentSnapshot, revision, selectedCache, currentGraph)
	if err != nil {
		return nil, selectedDiff, selectedReport, err
	}
	// Keep a bounded, detached chain. Build only the retained prefix instead
	// of allocating a temporary slice containing every ancestor version.
	limit := options.MaxCacheHistoryVersions
	session.cacheHistoryLimit = limit
	session.cacheInheritanceReport = selectedReport
	// Reuse the detached direct-parent snapshot already captured for candidate
	// selection above. Exporting it again would clone every completed scalar a
	// second time, and could observe a later lazy-completion state if the parent
	// is being forced concurrently.
	parentVersion := candidates[0]
	totalHistoryVersions := 1 + len(previous.cacheHistory)
	keep := limit
	if keep > totalHistoryVersions {
		keep = totalHistoryVersions
	}
	session.cacheHistory = make([]memberValueCacheVersion, 0, keep)
	ancestorKeep := 0
	if keep > 0 {
		session.cacheHistory = append(session.cacheHistory, parentVersion)
		ancestorKeep = keep - 1
		session.cacheHistory = append(session.cacheHistory, previous.cacheHistory[:ancestorKeep]...)
	}
	if keep == 0 {
		session.cacheHistoryEvictedVersions++
		session.cacheHistoryEvictedEntries += parentVersion.stats.Entries
		session.cacheHistoryEvictedBytes += parentVersion.stats.EstimatedBytes
	}
	for _, evicted := range previous.cacheHistory[ancestorKeep:] {
		session.cacheHistoryEvictedVersions++
		if evicted.cache == nil {
			continue
		}
		session.cacheHistoryEvictedEntries += evicted.stats.Entries
		session.cacheHistoryEvictedBytes += evicted.stats.EstimatedBytes
	}
	// Cache history is immutable after construction. Precompute the detached
	// public summary and aggregate footprint once so snapshot reads only need
	// to copy a compact value slice.
	session.cacheHistorySummary = make([]EvaluationSessionCacheHistoryEntry, 0, len(session.cacheHistory))
	for _, version := range session.cacheHistory {
		session.cacheHistorySummary = append(session.cacheHistorySummary, EvaluationSessionCacheHistoryEntry{
			Revision: version.revision, Entries: version.stats.Entries, EstimatedBytes: version.stats.EstimatedBytes,
		})
		if version.cache != nil {
			session.cacheHistoryEntries += version.stats.Entries
			session.cacheHistoryEstimatedBytes += version.stats.EstimatedBytes
		}
	}
	return session, selectedDiff, selectedReport, nil
}

// NewEvaluationSessionWithMemberCache creates a new execution version and seeds
// unchanged section members with previously validated immutable scalar values.
// The caller must ensure relevant host bindings, builtin registries, and external
// effect inputs are unchanged; the section dependency graph cannot fingerprint them.
func NewEvaluationSessionWithMemberCache(evaluator *Evaluator, program *ast.Program, environment *Environment, revision uint64, cache *MemberValueCache) (*EvaluationSession, error) {
	if program == nil {
		return nil, fmt.Errorf("%w: nil M program", ErrProgramHasNoExpression)
	}
	if program.HasSyntaxErrors {
		return nil, ErrProgramHasSyntaxErrors
	}
	if evaluator == nil {
		evaluator = NewEvaluator()
	}
	return newEvaluationSessionFromSnapshot(evaluator, ast.CloneProgram(program), environment, revision, cache, nil)
}

func newEvaluationSessionFromSnapshot(evaluator *Evaluator, programSnapshot *ast.Program, environment *Environment, revision uint64, cache *MemberValueCache, dependencyGraph *semantic.DependencyGraph) (*EvaluationSession, error) {
	environmentSnapshot := snapshotEnvironment(environment)
	hostEnvironmentFingerprint := "nil-environment"
	if environment != nil {
		hostEnvironmentFingerprint = environmentSnapshot.Fingerprint()
	}
	// The session keeps the nil lineage so its fingerprint stays
	// "nil-environment", but evaluation still needs a root scope. A fresh empty
	// root matches what a nil host environment meant before snapshots stopped
	// materialising one, and it never leaks bindings into the caller.
	evaluationEnvironment := environmentSnapshot
	if evaluationEnvironment == nil {
		evaluationEnvironment = NewEnvironment(nil)
	}
	session := &EvaluationSession{
		executionGate: make(chan struct{}, 1),
		resources: make(map[uint64]sessionResource),
		revision:    revision,
		evaluator:   evaluator,
		program:     programSnapshot,
		environment: environmentSnapshot,
		hostEnvironmentFingerprint: hostEnvironmentFingerprint,
		memberValues: cache.snapshot(hostEnvironmentFingerprint),
		memberThunks: make(map[semantic.MemberIdentity]*Thunk),
		memberCacheExcluded: make(map[semantic.MemberIdentity]struct{}),
		dependencyGraph: dependencyGraph,
		cacheHistoryLimit: maxMemberValueCacheHistory,
	}
	session.executionGate <- struct{}{}
	if len(programSnapshot.Sections) != 0 && session.dependencyGraph == nil {
		session.dependencyGraph = semantic.BuildDependencyGraph(programSnapshot, semantic.Resolve(programSnapshot))
	}
	// The dependency graph is immutable after session construction. Cache its
	// component count once instead of allocating a dependency-order snapshot
	// on every Stats() call.
	if session.dependencyGraph != nil {
		components := session.dependencyGraph.DependencyOrder()
		session.dependencyComponents = len(components)
		session.memberStatusOrder = make([]semantic.MemberIdentity, 0, len(session.dependencyGraph.Nodes))
		for _, component := range components {
			for _, member := range component {
				if identity, ok := session.dependencyGraph.IdentityOf(member); ok {
					session.memberStatusOrder = append(session.memberStatusOrder, identity)
				}
			}
		}
	}
	session.result = NewThunk(func(context *EvaluationContext) (Value, error) {
		if programSnapshot.Expression != nil {
			if len(programSnapshot.Sections) != 0 {
				return Value{}, ErrInvalidProgramShape
			}
			return evaluator.EvaluateWithContext(programSnapshot.Expression, evaluationEnvironment, context)
		}
		session.mu.Lock()
		defer session.mu.Unlock()
		value, _, _, err := evaluator.evaluateProgramWithMemberValuesAndCollector(programSnapshot, evaluationEnvironment, session.memberValues, session.memberThunks)
		return value, err
	})
	return session, nil
}


// MemberDependentSnapshot describes one member and its direct section-member consumers.
// Dependents preserve source order and the snapshot never evaluates a member.
type MemberDependentSnapshot struct {
	Identity   semantic.MemberIdentity
	Dependents []semantic.MemberIdentity
}

// MemberDependents returns a detached reverse-dependency snapshot for every
// member in dependency-first SCC order. It does not evaluate any member.
// Duplicate declaration identities remain separate entries because each
// entry represents one concrete declaration in the session's syntax snapshot.
func (s *EvaluationSession) MemberDependents() []MemberDependentSnapshot {
	if s == nil || s.dependencyGraph == nil {
		return nil
	}
	var result []MemberDependentSnapshot
	for _, component := range s.dependencyGraph.DependencyOrder() {
		for _, member := range component {
			identity, ok := s.dependencyGraph.IdentityOf(member)
			if !ok {
				continue
			}
			snapshot := MemberDependentSnapshot{Identity: identity}
			for _, dependent := range s.dependencyGraph.DependentsOf(member) {
				if dependentIdentity, exists := s.dependencyGraph.IdentityOf(dependent); exists {
					snapshot.Dependents = append(snapshot.Dependents, dependentIdentity)
				}
			}
			result = append(result, snapshot)
		}
	}
	return result
}

// MemberDependencySnapshot describes one member's direct section-member inputs.
// Dependencies preserve the graph's source-expression discovery order.
type MemberDependencySnapshot struct {
	Identity     semantic.MemberIdentity
	Dependencies []semantic.MemberIdentity
}

// MemberDependencies returns a detached direct-dependency snapshot for every
// member in dependency-first SCC order. It does not evaluate any member.
// Duplicate declaration identities remain separate entries because each
// entry represents one concrete declaration in the session's syntax snapshot.
func (s *EvaluationSession) MemberDependencies() []MemberDependencySnapshot {
	if s == nil || s.dependencyGraph == nil {
		return nil
	}
	var result []MemberDependencySnapshot
	for _, component := range s.dependencyGraph.DependencyOrder() {
		for _, member := range component {
			identity, ok := s.dependencyGraph.IdentityOf(member)
			if !ok {
				continue
			}
			snapshot := MemberDependencySnapshot{Identity: identity}
			if node := s.dependencyGraph.Nodes[member]; node != nil {
				snapshot.Dependencies = make([]semantic.MemberIdentity, 0, len(node.Dependencies))
				for _, dependency := range node.Dependencies {
					if dependencyIdentity, exists := s.dependencyGraph.IdentityOf(dependency); exists {
						snapshot.Dependencies = append(snapshot.Dependencies, dependencyIdentity)
					}
				}
			}
			result = append(result, snapshot)
		}
	}
	return result
}
// AffectedDependencyComponents returns the dependency-first SCC schedule
// restricted to the transitive reverse-dependency closure of changed members.
// Unknown identities are ignored, duplicate identities are collapsed, and an
// affected SCC is always returned in full. The result is detached.
func (s *EvaluationSession) AffectedDependencyComponents(changed ...semantic.MemberIdentity) [][]semantic.MemberIdentity {
	if s == nil || s.dependencyGraph == nil || len(changed) == 0 {
		return nil
	}
	affectedMembers := s.dependencyGraph.AffectedByIdentities(changed...)
	if len(affectedMembers) == 0 {
		return nil
	}
	affected := make(map[*ast.SectionMember]struct{}, len(affectedMembers))
	for _, member := range affectedMembers {
		affected[member] = struct{}{}
	}
	var result [][]semantic.MemberIdentity
	for _, component := range s.dependencyGraph.DependencyOrder() {
		componentAffected := false
		for _, member := range component {
			if _, ok := affected[member]; ok {
				componentAffected = true
				break
			}
		}
		if !componentAffected {
			continue
		}
		identities := make([]semantic.MemberIdentity, 0, len(component))
		for _, member := range component {
			if identity, ok := s.dependencyGraph.IdentityOf(member); ok {
				identities = append(identities, identity)
			}
		}
		if len(identities) != 0 {
			result = append(result, identities)
		}
	}
	return result
}

// AffectedDependencyComponentsForDiff projects a semantic graph diff onto
// this session's current dependency-first SCC schedule. The previous session
// supplies the old graph needed to preserve consumers of removed declarations.
func (s *EvaluationSession) AffectedDependencyComponentsForDiff(previous *EvaluationSession, diff semantic.DependencyGraphDiff) [][]semantic.MemberIdentity {
	if s == nil || s.dependencyGraph == nil {
		return nil
	}
	var previousGraph *semantic.DependencyGraph
	if previous != nil {
		previousGraph = previous.dependencyGraph
	}
	return diff.AffectedComponents(previousGraph, s.dependencyGraph)
}

// DependencyComponents returns the session's immutable dependency schedule as
// stable member identities. Each inner slice is one strongly connected
// component; dependencies precede their consumers. The returned slices are
// detached and may be modified by the caller.
func (s *EvaluationSession) DependencyComponents() [][]semantic.MemberIdentity {
	if s == nil || s.dependencyGraph == nil {
		return nil
	}
	components := s.dependencyGraph.DependencyOrder()
	result := make([][]semantic.MemberIdentity, 0, len(components))
	for _, component := range components {
		identities := make([]semantic.MemberIdentity, 0, len(component))
		for _, member := range component {
			if identity, ok := s.dependencyGraph.IdentityOf(member); ok {
				identities = append(identities, identity)
			}
		}
		result = append(result, identities)
	}
	return result
}

// Revision identifies the caller-supplied source version represented by this
// session. It is metadata only; revisions are not globally allocated.
func (s *EvaluationSession) Revision() uint64 {
	if s == nil {
		return 0
	}
	return s.revision
}

// Evaluate evaluates this program version with a fresh evaluation context.
// The resulting top-level value is memoized by the session's result thunk.
func (s *EvaluationSession) Evaluate() (Value, error) {
	return s.EvaluateWithContext(NewEvaluationContext())
}

// EvaluateWithContext evaluates this program version while preserving the
// caller's cancellation, resource budgets, and active thunk chain for eager
// expression documents. Section documents are initialized lazily; their
// member thunks receive the context supplied later when those members are forced.
// Concurrent callers share result publication but retain their own contexts.
func (s *EvaluationSession) EvaluateWithContext(context *EvaluationContext) (Value, error) {
	if s == nil || s.result == nil {
		return Value{}, fmt.Errorf("nil M evaluation session")
	}
	s.evaluationCalls.Add(1)
	value, err := s.result.Force(context)
	if err != nil {
		s.evaluationFailures.Add(1)
	}
	return value, err
}


// ExportCompletedMemberValues returns a detached cache of scalar section-member
// results that have already completed successfully. It never forces pending
// members. The cache is bound to this session's captured host environment.
func (s *EvaluationSession) ExportCompletedMemberValues() *MemberValueCache {
	cache := NewMemberValueCache()
	if s == nil {
		return cache
	}
	cache.bindEnvironmentFingerprint(s.hostEnvironmentFingerprint)
	s.mu.RLock()
	defer s.mu.RUnlock()
	for identity, value := range s.memberValues {
		if _, excluded := s.memberCacheExcluded[identity]; excluded {
			continue
		}
		_ = cache.Store(identity, value)
	}
	for identity, thunk := range s.memberThunks {
		if _, excluded := s.memberCacheExcluded[identity]; excluded {
			continue
		}
		if value, ok := thunk.CompletedValue(); ok {
			_ = cache.Store(identity, value)
		}
	}
	return cache
}
