package runtime

import (
	"context"
	"errors"
	"fmt"
	stdRuntime "runtime"
	"sync"

	"github.com/jilieryuyi/go-m/semantic"
)

// ErrCyclicThunk indicates that forcing a thunk already active in the current
// evaluation chain would create a recursive value dependency.
var ErrCyclicThunk = errors.New("cyclic thunk evaluation")

// ErrInvalidThunk indicates that a thunk has no evaluator.
var ErrInvalidThunk = errors.New("thunk evaluator is nil")

// ErrEvaluationRowLimit indicates that one logical evaluation consumed more table rows than allowed.
var (
	ErrEvaluationRowLimit   = errors.New("evaluation row budget exceeded")
	ErrEvaluationByteLimit  = errors.New("evaluation byte budget exceeded")
	ErrEvaluationDepthLimit = errors.New("evaluation depth limit exceeded")
	ErrEvaluationWorkLimit  = errors.New("evaluation work budget exceeded")
)

// DefaultEvaluationRowLimit bounds row traversal and materialization across one evaluation.
const (
	DefaultEvaluationRowLimit   int64 = 1_000_000
	DefaultEvaluationByteLimit  int64 = 64 << 20
	DefaultEvaluationDepthLimit int   = 512
	DefaultEvaluationWorkLimit  int64 = 10_000_000
)

type thunkState uint8

const (
	thunkPending thunkState = iota
	thunkEvaluating
	thunkEvaluated
	thunkFailed
)

// EvaluationContext tracks the active thunk chain for one logical evaluation.
// A context may be passed through nested evaluator calls, but should not be
// shared by independent goroutines.
type EvaluationContext struct {
	mu          sync.Mutex
	active      map[*Thunk]bool
	hostContext context.Context
	maxRows     int64
	rowsUsed    int64
	maxBytes    int64
	bytesUsed   int64
	maxWork     int64
	workUsed    int64
	maxDepth    int
	depth       int
	// limitsInitialized distinguishes an explicit zero resource budget from
	// the zero-value context. Constructors set it; a zero-value context keeps
	// the historical safe defaults.
	limitsInitialized         bool
	postCancellationDeferrals int
	postCancellationEpoch     uint64
	temporalConversionContext TemporalConversionContext
}

// evaluationContextByteBudgetObservation describes one successful increase to
// an EvaluationContext byte balance. It complements retained-reservation
// tracing by exposing direct budget charges that do not have token owners.
type evaluationContextByteBudgetObservation struct {
	operation string
	context   *EvaluationContext
	bytes     int64
	before    int64
	after     int64
	callsite  string
}

var evaluationContextByteBudgetObserver struct {
	sync.RWMutex
	fn func(evaluationContextByteBudgetObservation)
}

func setEvaluationContextByteBudgetObserver(observer func(evaluationContextByteBudgetObservation)) func() {
	evaluationContextByteBudgetObserver.Lock()
	previous := evaluationContextByteBudgetObserver.fn
	evaluationContextByteBudgetObserver.fn = observer
	evaluationContextByteBudgetObserver.Unlock()
	return func() {
		evaluationContextByteBudgetObserver.Lock()
		evaluationContextByteBudgetObserver.fn = previous
		evaluationContextByteBudgetObserver.Unlock()
	}
}

func notifyEvaluationContextByteBudgetObserver(operation string, context *EvaluationContext, bytes, before, after int64) {
	if bytes == 0 {
		return
	}
	evaluationContextByteBudgetObserver.RLock()
	observer := evaluationContextByteBudgetObserver.fn
	evaluationContextByteBudgetObserver.RUnlock()
	if observer == nil {
		return
	}
	var pcs [8]uintptr
	n := stdRuntime.Callers(3, pcs[:])
	frames := stdRuntime.CallersFrames(pcs[:n])
	var callers []string
	for len(callers) < 5 {
		frame, more := frames.Next()
		callers = append(callers, fmt.Sprintf("%s:%d", frame.File, frame.Line))
		if !more {
			break
		}
	}
	observer(evaluationContextByteBudgetObservation{
		operation: operation, context: context, bytes: bytes,
		before: before, after: after, callsite: fmt.Sprint(callers),
	})
}

// NewEvaluationContext creates an empty evaluation-chain context.
func NewEvaluationContext() *EvaluationContext {
	return NewEvaluationContextWithContext(context.Background())
}

// NewEvaluationContextWithContext creates an evaluation chain bound to a
// host cancellation/deadline context.
func NewEvaluationContextWithContext(hostContext context.Context) *EvaluationContext {
	if hostContext == nil {
		hostContext = context.Background()
	}
	return NewEvaluationContextWithRowLimit(hostContext, DefaultEvaluationRowLimit)
}

// NewEvaluationContextWithRowLimit creates an evaluation context with one shared
// row-traversal budget. A non-positive limit selects DefaultEvaluationRowLimit.
func NewEvaluationContextWithRowLimit(hostContext context.Context, maxRows int64) *EvaluationContext {
	if hostContext == nil {
		hostContext = context.Background()
	}
	if maxRows <= 0 {
		maxRows = DefaultEvaluationRowLimit
	}
	return NewEvaluationContextWithLimits(hostContext, maxRows, DefaultEvaluationByteLimit)
}

// NewEvaluationContextWithLimits creates an evaluation context with shared row and byte budgets.
// Non-positive limits select their respective safe defaults.
func NewEvaluationContextWithLimits(hostContext context.Context, maxRows, maxBytes int64) *EvaluationContext {
	return NewEvaluationContextWithExecutionLimits(hostContext, maxRows, maxBytes, DefaultEvaluationDepthLimit)
}

// NewEvaluationContextWithExecutionLimits creates an evaluation context with
// shared row, byte, and nested-evaluation budgets. Non-positive limits select
// their respective safe defaults.
func NewEvaluationContextWithExecutionLimits(hostContext context.Context, maxRows, maxBytes int64, maxDepth int) *EvaluationContext {
	return NewEvaluationContextWithExecutionLimitsAndWork(hostContext, maxRows, maxBytes, maxDepth, DefaultEvaluationWorkLimit)
}

// NewEvaluationContextWithExecutionLimitsAndWork creates an evaluation context
// with explicit row, byte, depth, and computational-work budgets. Negative
// row/byte budgets and non-positive depth/work budgets select safe defaults;
// zero row/byte budgets are enforced as literal zero limits.
func NewEvaluationContextWithExecutionLimitsAndWork(hostContext context.Context, maxRows, maxBytes int64, maxDepth int, maxWork int64) *EvaluationContext {
	if hostContext == nil {
		hostContext = context.Background()
	}
	if maxRows < 0 {
		maxRows = DefaultEvaluationRowLimit
	}
	if maxBytes < 0 {
		maxBytes = DefaultEvaluationByteLimit
	}
	if maxDepth <= 0 {
		maxDepth = DefaultEvaluationDepthLimit
	}
	if maxWork <= 0 {
		maxWork = DefaultEvaluationWorkLimit
	}
	return &EvaluationContext{
		active: make(map[*Thunk]bool), hostContext: hostContext,
		maxRows: maxRows, maxBytes: maxBytes, maxWork: maxWork, maxDepth: maxDepth,
		limitsInitialized:         true,
		temporalConversionContext: DefaultTemporalConversionContext(),
	}
}

// NewEvaluationContextWithTemporalConversionContext creates an evaluation
// context with an explicit temporal conversion policy. The policy is immutable
// for the lifetime of the evaluation and is inherited by every nested native
// call that receives this context.
func NewEvaluationContextWithTemporalConversionContext(hostContext context.Context, temporalContext TemporalConversionContext) *EvaluationContext {
	return NewEvaluationContextWithExecutionLimitsAndWorkAndTemporalConversionContext(
		hostContext,
		DefaultEvaluationRowLimit,
		DefaultEvaluationByteLimit,
		DefaultEvaluationDepthLimit,
		DefaultEvaluationWorkLimit,
		temporalContext,
	)
}

// NewEvaluationContextWithExecutionLimitsAndWorkAndTemporalConversionContext
// combines the host's resource limits with an explicit temporal conversion
// policy. Non-positive limits retain the standard safe defaults.
func NewEvaluationContextWithExecutionLimitsAndWorkAndTemporalConversionContext(
	hostContext context.Context,
	maxRows, maxBytes int64,
	maxDepth int,
	maxWork int64,
	temporalContext TemporalConversionContext,
) *EvaluationContext {
	result := NewEvaluationContextWithExecutionLimitsAndWork(hostContext, maxRows, maxBytes, maxDepth, maxWork)
	result.temporalConversionContext = temporalContext
	return result
}

// TemporalConversionContext returns this evaluation's immutable temporal
// conversion policy. A nil evaluation context uses the deterministic UTC default.
func (c *EvaluationContext) TemporalConversionContext() TemporalConversionContext {
	if c == nil {
		return DefaultTemporalConversionContext()
	}
	return c.temporalConversionContext
}

// ByteLimit reports the maximum number of bytes this evaluation may account for.
func (c *EvaluationContext) ByteLimit() int64 {
	if c == nil {
		return DefaultEvaluationByteLimit
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.byteLimitLocked()
}

func (c *EvaluationContext) byteLimitLocked() int64 {
	if c == nil || !c.limitsInitialized {
		return DefaultEvaluationByteLimit
	}
	return c.maxBytes
}

func (c *EvaluationContext) rowLimitLocked() int64 {
	if c == nil || !c.limitsInitialized {
		return DefaultEvaluationRowLimit
	}
	return c.maxRows
}

func (c *EvaluationContext) workLimitLocked() int64 {
	if c == nil || !c.limitsInitialized {
		return DefaultEvaluationWorkLimit
	}
	return c.maxWork
}

func (c *EvaluationContext) depthLimitLocked() int {
	if c == nil || !c.limitsInitialized {
		return DefaultEvaluationDepthLimit
	}
	return c.maxDepth
}

// BytesConsumed reports the cumulative bytes charged to this evaluation.
func (c *EvaluationContext) BytesConsumed() int64 {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.bytesUsed
}

// consumeResources reserves row and byte budgets atomically for constructors
// that allocate a known number of logical items and a known backing size.
func (c *EvaluationContext) consumeResources(rows, bytes int64) error {
	if rows < 0 {
		return fmt.Errorf("negative row resource reservation: %d", rows)
	}
	if bytes < 0 {
		return fmt.Errorf("negative byte resource reservation: %d", bytes)
	}
	if rows == 0 && bytes == 0 {
		return nil
	}
	if c == nil {
		if rows > 0 {
			return ErrEvaluationRowLimit
		}
		return ErrEvaluationByteLimit
	}
	if err := checkInvocationCompletionContext(c); err != nil {
		return err
	}
	c.mu.Lock()
	rowLimit := c.rowLimitLocked()
	byteLimit := c.byteLimitLocked()
	if rows > 0 && rows > rowLimit-c.rowsUsed {
		alreadyUsed := c.rowsUsed
		c.mu.Unlock()
		return fmt.Errorf("%w: limit %d, already consumed %d, requested %d", ErrEvaluationRowLimit, rowLimit, alreadyUsed, rows)
	}
	if bytes > 0 && bytes > byteLimit-c.bytesUsed {
		alreadyUsed := c.bytesUsed
		c.mu.Unlock()
		return fmt.Errorf("%w: limit %d, already consumed %d, requested %d", ErrEvaluationByteLimit, byteLimit, alreadyUsed, bytes)
	}
	before := c.bytesUsed
	if rows > 0 {
		c.rowsUsed += rows
	}
	if bytes > 0 {
		c.bytesUsed += bytes
	}
	after := c.bytesUsed
	c.mu.Unlock()
	notifyEvaluationContextByteBudgetObserver("consume-resources", c, bytes, before, after)
	return nil
}

// WorkLimit reports the maximum computational work units for this evaluation.
func (c *EvaluationContext) WorkLimit() int64 {
	if c == nil {
		return DefaultEvaluationWorkLimit
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.workLimitLocked()
}

// WorkConsumed reports the computational work units reserved by this evaluation.
func (c *EvaluationContext) WorkConsumed() int64 {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.workUsed
}

// consumeWorkAndBytes atomically reserves estimated CPU work and scratch memory.
// Failed reservations leave both counters unchanged.
func (c *EvaluationContext) consumeWorkAndBytes(work, bytes int64) error {
	if work < 0 || bytes < 0 {
		return fmt.Errorf("negative evaluation resource reservation")
	}
	if work == 0 && bytes == 0 {
		return nil
	}
	if c == nil {
		if work > 0 {
			return ErrEvaluationWorkLimit
		}
		return ErrEvaluationByteLimit
	}
	if err := checkInvocationCompletionContext(c); err != nil {
		return err
	}
	c.mu.Lock()
	workLimit := c.workLimitLocked()
	byteLimit := c.byteLimitLocked()
	if work > workLimit-c.workUsed {
		alreadyUsed := c.workUsed
		c.mu.Unlock()
		return fmt.Errorf("%w: limit %d, already consumed %d, requested %d", ErrEvaluationWorkLimit, workLimit, alreadyUsed, work)
	}
	if bytes > byteLimit-c.bytesUsed {
		alreadyUsed := c.bytesUsed
		c.mu.Unlock()
		return fmt.Errorf("%w: limit %d, already consumed %d, requested %d", ErrEvaluationByteLimit, byteLimit, alreadyUsed, bytes)
	}
	before := c.bytesUsed
	c.workUsed += work
	c.bytesUsed += bytes
	after := c.bytesUsed
	c.mu.Unlock()
	notifyEvaluationContextByteBudgetObserver("consume-work-and-bytes", c, bytes, before, after)
	return nil
}

// consumeBytes charges serialized payload bytes to the shared evaluation budget.
func (c *EvaluationContext) consumeBytes(count int64) error {
	if count < 0 {
		return fmt.Errorf("negative byte resource reservation: %d", count)
	}
	if count == 0 {
		return nil
	}
	if c == nil {
		return ErrEvaluationByteLimit
	}
	if err := checkInvocationCompletionContext(c); err != nil {
		return err
	}
	return c.chargeBytes(count)
}

// consumeBytesWithoutCancellation charges the same byte budget without treating
// a canceled host context as a budget failure. A completion boundary must be
// able to account for a callback result it is about to publish before the
// cancellation is reported to the consumer.
func (c *EvaluationContext) consumeBytesWithoutCancellation(count int64) error {
	if count < 0 {
		return fmt.Errorf("negative byte resource reservation: %d", count)
	}
	if count == 0 {
		return nil
	}
	if c == nil {
		return ErrEvaluationByteLimit
	}
	return c.chargeBytes(count)
}

func (c *EvaluationContext) chargeBytes(count int64) error {
	c.mu.Lock()
	limit := c.byteLimitLocked()
	if count > limit-c.bytesUsed {
		alreadyUsed := c.bytesUsed
		c.mu.Unlock()
		return fmt.Errorf("%w: limit %d, already consumed %d, requested %d", ErrEvaluationByteLimit, limit, alreadyUsed, count)
	}
	before := c.bytesUsed
	c.bytesUsed += count
	after := c.bytesUsed
	c.mu.Unlock()
	notifyEvaluationContextByteBudgetObserver("charge-bytes", c, count, before, after)
	return nil
}

// transferBytesTo atomically moves an existing byte charge between evaluation
// contexts. A package-level gate serializes cross-context lock acquisition so
// concurrent A->B and B->A transfers cannot deadlock.
var evaluationContextTransferMu sync.Mutex

// transferBytesFromMany atomically consolidates byte charges from multiple
// source contexts into c. Cross-context transfers share the package gate;
// holding every context lock through validation and commit prevents partial
// ownership changes when one source or the destination cannot satisfy the move.
func (c *EvaluationContext) transferBytesFromMany(sources map[*EvaluationContext]int64) error {
	if c == nil {
		return ErrEvaluationByteLimit
	}
	if len(sources) == 0 {
		return nil
	}
	evaluationContextTransferMu.Lock()
	defer evaluationContextTransferMu.Unlock()

	c.mu.Lock()
	defer c.mu.Unlock()
	total := int64(0)
	const maxInt64 = int64(^uint64(0) >> 1)
	for source, count := range sources {
		if source == nil || count < 0 {
			return fmt.Errorf("invalid retained byte transfer source")
		}
		if source == c || count == 0 {
			continue
		}
		if total > maxInt64-count {
			return fmt.Errorf("retained byte transfer size overflow")
		}
		total += count
	}
	// Validate every source before changing any balance. The transfer gate
	// serializes other cross-context moves; per-context locks protect ordinary
	// reservations and refunds while this complete transaction is checked.
	locked := make([]*EvaluationContext, 0, len(sources))
	for source, count := range sources {
		if source == nil || source == c || count == 0 {
			continue
		}
		source.mu.Lock()
		locked = append(locked, source)
	}
	defer func() {
		for i := len(locked) - 1; i >= 0; i-- {
			locked[i].mu.Unlock()
		}
	}()
	for source, count := range sources {
		if source == nil || source == c || count == 0 {
			continue
		}
		if count > source.bytesUsed {
			return fmt.Errorf("source evaluation context byte balance %d is smaller than transfer %d", source.bytesUsed, count)
		}
	}
	limit := c.byteLimitLocked()
	if total > limit-c.bytesUsed {
		return fmt.Errorf("%w: limit %d, already consumed %d, requested transfer %d", ErrEvaluationByteLimit, limit, c.bytesUsed, total)
	}
	for source, count := range sources {
		if source == nil || source == c || count == 0 {
			continue
		}
		source.bytesUsed -= count
	}
	c.bytesUsed += total
	return nil
}

func (c *EvaluationContext) transferBytesTo(destination *EvaluationContext, count int64) error {
	if count < 0 {
		return fmt.Errorf("negative byte resource transfer: %d", count)
	}
	if count == 0 {
		return nil
	}
	if c == nil || destination == nil {
		return ErrEvaluationByteLimit
	}
	if c == destination {
		return nil
	}
	// Ownership moves before cancellation is observed. Callers that must not
	// adopt a canceled destination check it themselves before transferring, so
	// a canceled destination still ends up owning a charge its caller can
	// refund through the usual retry path.

	evaluationContextTransferMu.Lock()
	defer evaluationContextTransferMu.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	destination.mu.Lock()
	defer destination.mu.Unlock()

	if count > c.bytesUsed {
		return fmt.Errorf("source evaluation context byte balance %d is smaller than transfer %d", c.bytesUsed, count)
	}
	limit := destination.byteLimitLocked()
	if count > limit-destination.bytesUsed {
		return fmt.Errorf("%w: limit %d, already consumed %d, requested transfer %d", ErrEvaluationByteLimit, limit, destination.bytesUsed, count)
	}
	c.bytesUsed -= count
	destination.bytesUsed += count
	return nil
}

// releaseBytes returns a previously reserved retained-resource estimate when
// the allocation transaction is abandoned before publishing its state.
func (c *EvaluationContext) releaseBytes(count int64) bool {
	_, _, released := c.releaseBytesWithBalance(count)
	return released
}

// releaseBytesWithBalance refunds bytes and returns the aggregate balance
// observed immediately before and after the operation under the same lock.
// Keeping the snapshot atomic with the mutation makes cleanup diagnostics
// reliable when unrelated users share the evaluation context.
func (c *EvaluationContext) releaseBytesWithBalance(count int64) (before, after int64, released bool) {
	if c == nil {
		return 0, 0, count <= 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	before = c.bytesUsed
	if count <= 0 {
		return before, before, true
	}
	// A refund must never consume charges owned by another reservation.
	// Report failure so the caller can preserve its ownership token and retry
	// rather than silently dropping a charge that was not actually refunded.
	if count > c.bytesUsed {
		return before, before, false
	}
	c.bytesUsed -= count
	return before, c.bytesUsed, true
}

// RowLimit reports the maximum number of rows this evaluation may consume.
func (c *EvaluationContext) RowLimit() int64 {
	if c == nil {
		return DefaultEvaluationRowLimit
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.rowLimitLocked()
}

// ResourceUsage returns a consistent snapshot of the row and byte budgets consumed.
// Unlike calling RowsConsumed and BytesConsumed separately, both values are read
// under one lock and therefore describe the same accounting instant.
func (c *EvaluationContext) ResourceUsage() (rows, bytes int64) {
	if c == nil {
		return 0, 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.rowsUsed, c.bytesUsed
}

// RowsConsumed reports the number of row items consumed by this evaluation.
func (c *EvaluationContext) RowsConsumed() int64 {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.rowsUsed
}

// consumeRows charges row traversal to the shared evaluation budget.
func (c *EvaluationContext) consumeRows(count int64) error {
	if count < 0 {
		return fmt.Errorf("negative row resource reservation: %d", count)
	}
	if count == 0 {
		return nil
	}
	if c == nil {
		return ErrEvaluationRowLimit
	}
	if err := checkInvocationCompletionContext(c); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	limit := c.rowLimitLocked()
	if count > limit-c.rowsUsed {
		return fmt.Errorf("%w: limit %d, already consumed %d, requested %d", ErrEvaluationRowLimit, limit, c.rowsUsed, count)
	}
	c.rowsUsed += count
	return nil
}

// enterEvaluationDepth reserves one evaluator frame and returns a release
// function. Nested lazy evaluations share this budget.
func (c *EvaluationContext) enterEvaluationDepth() (func(), error) {
	if c == nil {
		return func() {}, ErrEvaluationDepthLimit
	}
	if err := c.HostContext().Err(); err != nil && !c.postCancellationDeferred() {
		return func() {}, err
	}
	c.mu.Lock()
	limit := c.depthLimitLocked()
	if c.depth >= limit {
		c.mu.Unlock()
		return func() {}, fmt.Errorf("%w: limit %d", ErrEvaluationDepthLimit, limit)
	}
	c.depth++
	c.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			c.mu.Lock()
			c.depth--
			c.mu.Unlock()
		})
	}, nil
}

// DepthLimit reports the maximum nested evaluator frames for one evaluation.
func (c *EvaluationContext) DepthLimit() int {
	if c == nil {
		return DefaultEvaluationDepthLimit
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.depthLimitLocked()
}

// DepthConsumed reports the current nested evaluator frame count.
func (c *EvaluationContext) DepthConsumed() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.depth
}

// HostContext returns the cancellation/deadline context supplied by the host.
func (c *EvaluationContext) HostContext() context.Context {
	if c == nil || c.hostContext == nil {
		return context.Background()
	}
	return c.hostContext
}

// deferPostCancellationForCallback lets a stateful callback finish the
// resource admission and validation needed to publish a successful result
// before its owner observes cancellation. Invocation-entry checks remain
// active; only completion checks are deferred while this scope is active.
func (c *EvaluationContext) deferPostCancellationForCallback() func() {
	if c == nil {
		return func() {}
	}
	c.mu.Lock()
	// A completion scope may defer cancellation only when it starts before
	// cancellation, or when it is nested inside an already-active scope.
	// Otherwise a pre-canceled invocation could create its own exemption and
	// bypass the ordinary entry check.
	if c.postCancellationDeferrals == 0 && c.HostContext().Err() != nil {
		c.mu.Unlock()
		return func() {}
	}
	c.postCancellationDeferrals++
	c.postCancellationEpoch++
	c.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			c.mu.Lock()
			if c.postCancellationDeferrals > 0 {
				c.postCancellationDeferrals--
			}
			c.mu.Unlock()
		})
	}
}

// checkInvocationCompletionContext preserves ordinary cancellation semantics,
// except while a callback's completion scope is active. Resource admission and
// result validation may finish in that scope; the lifecycle owner reports
// cancellation immediately after committing the completed result.
func checkInvocationCompletionContext(c *EvaluationContext) error {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	deferred := c.postCancellationDeferrals > 0
	c.mu.Unlock()
	if deferred {
		return nil
	}
	return checkInvocationContext(c)
}

// postCancellationDeferred reports whether a successful callback result may be
// published and validated before its owner observes host cancellation.
func (c *EvaluationContext) postCancellationDeferred() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.postCancellationDeferrals > 0
}

// postCancellationCompletionEpoch identifies callback-completion scopes that
// began while a thunk evaluator was already running. A thunk may publish a
// successful result after cancellation only when such a scope completed inside
// its own evaluation; thunks first forced from inside the callback observe the
// already-advanced epoch and retain ordinary cancellation behavior.
func (c *EvaluationContext) postCancellationCompletionEpoch() uint64 {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.postCancellationEpoch
}

func (c *EvaluationContext) enter(thunk *Thunk) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.active == nil {
		c.active = make(map[*Thunk]bool)
	}
	if c.active[thunk] {
		return false
	}
	c.active[thunk] = true
	return true
}

func (c *EvaluationContext) leave(thunk *Thunk) {
	c.mu.Lock()
	delete(c.active, thunk)
	c.mu.Unlock()
}

// ThunkEvaluator computes a value on first demand. The same evaluation
// context must be forwarded to nested Force calls to detect recursive cycles.
type ThunkEvaluator func(context *EvaluationContext) (Value, error)

// ThunkStatus describes the observable lifecycle state of a delayed computation.
type ThunkStatus uint8

const (
	ThunkPending ThunkStatus = iota
	ThunkEvaluating
	ThunkCompleted
	ThunkFailed
)

// Status returns the current thunk lifecycle state without forcing evaluation.
func (t *Thunk) Status() ThunkStatus {
	if t == nil {
		return ThunkFailed
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	switch t.state {
	case thunkPending:
		return ThunkPending
	case thunkEvaluating:
		return ThunkEvaluating
	case thunkEvaluated:
		return ThunkCompleted
	case thunkFailed:
		return ThunkFailed
	default:
		return ThunkFailed
	}
}

// Thunk is a thread-safe, memoizing delayed computation. Concurrent callers
// share one evaluation. Source errors are memoized; context-scoped cancellation
// and resource-budget failures leave the thunk retryable.
type Thunk struct {
	mu        sync.Mutex
	cond      *sync.Cond
	state     thunkState
	evaluator ThunkEvaluator
	// replayEvaluator retains the original producer for explicit ForceFresh
	// operations even after ordinary Force has memoized the value and cleared
	// evaluator. It is never invoked by ordinary Force.
	replayEvaluator  ThunkEvaluator
	value            Value
	err              error
	staticType       *semantic.Type
	knownKind        Kind
	hasKnownKind     bool
	depthTransparent bool
	propagatePanic   bool
}

// NewThunk creates a pending delayed computation.
func NewThunk(evaluator ThunkEvaluator) *Thunk {
	t := &Thunk{evaluator: evaluator}
	t.cond = sync.NewCond(&t.mu)
	return t
}

// enableFreshReplay retains the producer only for lazy record fields, whose
// owning operators may need to replay candidate-local field evaluation after
// ordinary Force has memoized and cleared the one-shot evaluator.
func (t *Thunk) enableFreshReplay() {
	if t == nil {
		return
	}
	t.mu.Lock()
	if t.replayEvaluator == nil {
		t.replayEvaluator = t.evaluator
	}
	t.mu.Unlock()
}

// completedValueForReplay exposes a read-only-by-convention snapshot for
// classifying a previously forced lazy record field. Join only inspects the
// returned Value's deferred shape; it never consumes or mutates the cached value.
func (t *Thunk) completedValueForReplay() (Value, bool) {
	if t == nil {
		return Value{}, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.state != thunkEvaluated || t.replayEvaluator == nil {
		return Value{}, false
	}
	return t.value, true
}

// newDepthTransparentThunk creates a thunk whose wrapper does not consume an
// evaluation depth frame and whose callback panics propagate unchanged. It is
// reserved for standard-library transform wrappers that delegate their only
// frame to the callback they invoke.
func newDepthTransparentThunk(evaluator ThunkEvaluator) *Thunk {
	thunk := NewThunk(evaluator)
	thunk.depthTransparent = true
	thunk.propagatePanic = true
	return thunk
}

// NewTypedThunk creates a lazy computation with a statically inferred type.
// The annotation is metadata only: creating or inspecting the thunk never
// evaluates its expression.
func NewTypedThunk(evaluator ThunkEvaluator, staticType semantic.Type) *Thunk {
	thunk := NewThunk(evaluator)
	copied := semantic.CloneType(staticType)
	thunk.staticType = &copied
	return thunk
}

// StaticType returns a detached static type annotation without forcing the thunk.
func (t *Thunk) StaticType() (semantic.Type, bool) {
	if t == nil {
		return semantic.Type{}, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.staticType == nil {
		return semantic.Type{}, false
	}
	return semantic.CloneType(*t.staticType), true
}

// setKnownKind records a kind proven directly by the source expression. It
// never evaluates the thunk and is used only for safe eager argument checks.
func (t *Thunk) setKnownKind(kind Kind) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.knownKind = kind
	t.hasKnownKind = true
	t.mu.Unlock()
}

// KnownKind reports a source-proven value kind without forcing the thunk.
func (t *Thunk) KnownKind() (Kind, bool) {
	if t == nil {
		return KindInvalid, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.knownKind, t.hasKnownKind
}

// CompletedValue returns a snapshot only after successful evaluation. It never
// forces a pending thunk and never exposes a failed or in-progress computation.
func (t *Thunk) CompletedValue() (Value, bool) {
	if t == nil {
		return Value{}, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.state != thunkEvaluated {
		return Value{}, false
	}
	value, ok := cloneReusableScalar(t.value)
	return value, ok
}

// Force evaluates the thunk at most once. Errors are memoized as well as
// successful values. Panics are recovered and cached as evaluation errors.
func (t *Thunk) Force(evalContext *EvaluationContext) (Value, error) {
	return t.force(evalContext, false)
}

// ForceWithCallbackCompletion commits a successful lazy callback result before
// reporting cancellation that occurred inside that callback. The caller must
// preserve its own state transition before observing the returned cancellation.
func (t *Thunk) ForceWithCallbackCompletion(evalContext *EvaluationContext) (Value, error) {
	return t.force(evalContext, true)
}

// ForceFresh evaluates the thunk's evaluator in an independent memoization
// cell. It is intended for explicitly candidate-local replay operations; the
// original thunk's cached value and state are never changed.
func (t *Thunk) ForceFresh(evalContext *EvaluationContext) (Value, error) {
	return t.forceFresh(evalContext, false)
}

// ForceFreshWithCallbackCompletion is the callback-completing variant of
// ForceFresh. A successful evaluator result is committed to the temporary
// thunk before post-callback cancellation is reported.
func (t *Thunk) ForceFreshWithCallbackCompletion(evalContext *EvaluationContext) (Value, error) {
	return t.forceFresh(evalContext, true)
}

func (t *Thunk) forceFresh(evalContext *EvaluationContext, commitCallbackResult bool) (Value, error) {
	if t == nil {
		return Value{}, ErrInvalidThunk
	}
	t.mu.Lock()
	evaluator := t.replayEvaluator
	if evaluator == nil {
		evaluator = t.evaluator
	}
	depthTransparent := t.depthTransparent
	propagatePanic := t.propagatePanic
	var staticType *semantic.Type
	if t.staticType != nil {
		copied := semantic.CloneType(*t.staticType)
		staticType = &copied
	}
	t.mu.Unlock()

	fresh := NewThunk(evaluator)
	fresh.depthTransparent = depthTransparent
	fresh.propagatePanic = propagatePanic
	fresh.staticType = staticType
	if commitCallbackResult {
		return fresh.ForceWithCallbackCompletion(evalContext)
	}
	return fresh.Force(evalContext)
}

func (t *Thunk) force(evalContext *EvaluationContext, commitCallbackResult bool) (Value, error) {
	if t == nil {
		return Value{}, ErrInvalidThunk
	}
	if evalContext == nil {
		evalContext = NewEvaluationContext()
	}
	if !evalContext.enter(t) {
		return Value{}, ErrCyclicThunk
	}
	defer evalContext.leave(t)

	t.mu.Lock()
	if err := evalContext.HostContext().Err(); err != nil &&
		!(commitCallbackResult && evalContext.postCancellationDeferred()) {
		t.mu.Unlock()
		return Value{}, err
	}
	for t.state == thunkEvaluating {
		hostContext := evalContext.HostContext()
		if err := hostContext.Err(); err != nil {
			t.mu.Unlock()
			return Value{}, err
		}
		// A condition-variable wait alone cannot observe this caller's
		// cancellation. Wake the waiter when its host context is canceled;
		// the callback takes the same mutex so the broadcast cannot be lost
		// between checking state and entering Wait.
		stopCancellationWake := context.AfterFunc(hostContext, func() {
			t.mu.Lock()
			t.cond.Broadcast()
			t.mu.Unlock()
		})
		t.cond.Wait()
		stopCancellationWake()
		if err := hostContext.Err(); err != nil {
			t.mu.Unlock()
			return Value{}, err
		}
	}
	switch t.state {
	case thunkEvaluated:
		value := t.value
		t.mu.Unlock()
		return value, nil
	case thunkFailed:
		err := t.err
		t.mu.Unlock()
		return Value{}, err
	case thunkPending:
		if t.evaluator == nil {
			t.state = thunkFailed
			t.err = ErrInvalidThunk
			t.cond.Broadcast()
			t.mu.Unlock()
			return Value{}, ErrInvalidThunk
		}
		t.state = thunkEvaluating
		evaluator := t.evaluator
		t.mu.Unlock()

		// A thunk evaluator is itself a nested evaluation frame. Charge the
		// shared depth budget only for the caller that actually owns execution;
		// cached reads and condition-variable waiters do not consume a frame.
		var leaveDepth func()
		if !t.depthTransparent {
			var depthErr error
			leaveDepth, depthErr = evalContext.enterEvaluationDepth()
			if depthErr != nil {
				t.mu.Lock()
				t.state = thunkPending
				t.err = nil
				t.cond.Broadcast()
				t.mu.Unlock()
				return Value{}, depthErr
			}
			defer leaveDepth()
		}

		// Remember callback completion scopes that begin inside this
		// evaluator. This grants publication only to the enclosing thunk that
		// owns the callback/commit boundary, not to unrelated lazy thunks first
		// forced after that boundary has begun.
		completionEpoch := evalContext.postCancellationCompletionEpoch()
		finishCallback := func() {}
		if commitCallbackResult {
			finishCallback = evalContext.deferPostCancellationForCallback()
		}
		defer finishCallback()
		var value Value
		var err error
		if t.propagatePanic {
			func() {
				defer func() {
					if recovered := recover(); recovered != nil {
						t.mu.Lock()
						t.state = thunkPending
						t.err = nil
						t.cond.Broadcast()
						t.mu.Unlock()
						panic(recovered)
					}
				}()
				value, err = evaluator(evalContext)
			}()
		} else {
			value, err = evaluateThunk(evaluator, evalContext)
		}
		finishCallback()
		// An evaluator may be supplied by an extension and may not poll its
		// context. Do not publish a successful result for a caller that was
		// canceled while the computation was running; leave the thunk retryable
		// unless the caller explicitly requested callback-completion semantics.
		t.mu.Lock()
		// Recheck while holding the publication mutex. The earlier evaluator
		// return check is not sufficient: cancellation may race with mutex
		// acquisition. An explicitly callback-completing thunk owns its direct
		// callback result and may publish it despite cancellation; ordinary
		// thunks still require a live context unless a nested callback-completion
		// scope began inside their evaluator. Nested thunk work remains scoped
		// to its own evaluator context.
		if contextErr := evalContext.HostContext().Err(); contextErr != nil &&
			!commitCallbackResult && evalContext.postCancellationCompletionEpoch() == completionEpoch {
			err = contextErr
			value = Value{}
		}
		if err != nil {
			if isTransientEvaluationError(err) {
				// The failure belongs to this caller's context, not to the
				// delayed computation. Keep the evaluator so another caller
				// with a live context or larger budget can retry it.
				t.state = thunkPending
				t.err = nil
			} else {
				t.state = thunkFailed
				t.err = err
				t.evaluator = nil
			}
		} else {
			t.state = thunkEvaluated
			t.value = value
			t.evaluator = nil
		}
		t.cond.Broadcast()
		t.mu.Unlock()
		return value, err
	default:
		t.mu.Unlock()
		return Value{}, fmt.Errorf("invalid thunk state")
	}
}

func evaluateThunk(evaluator ThunkEvaluator, context *EvaluationContext) (value Value, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			value = Value{}
			err = fmt.Errorf("thunk evaluator panic: %v", recovered)
		}
	}()
	return evaluator(context)
}

// isTransientEvaluationError reports evaluation-scoped failures and explicitly
// retryable callback failures that must not permanently poison a memoized thunk.
func isTransientEvaluationError(err error) bool {
	return errors.Is(err, ErrTableWorkingSetCleanup) ||
		errors.Is(err, errTableDistinctComparerRetry) ||
		errors.Is(err, context.Canceled) ||
		errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, ErrEvaluationRowLimit) ||
		errors.Is(err, ErrEvaluationByteLimit) ||
		errors.Is(err, ErrEvaluationDepthLimit) ||
		errors.Is(err, ErrEvaluationWorkLimit)
}
