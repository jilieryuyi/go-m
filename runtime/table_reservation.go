package runtime

import (
	"errors"
	"fmt"
	"reflect"
	stdRuntime "runtime"
	"sort"
	"strings"
	"sync"
)

// retainedByteReservation owns an exact subset of an EvaluationContext's byte
// budget. It is intentionally independent of BytesConsumed deltas, so other
// concurrent users of the context cannot be charged or refunded accidentally.
var ErrTableWorkingSetCleanup = errors.New("table working set cleanup failed")

type retainedByteReservation struct {
	mu sync.Mutex
	context *EvaluationContext
	bytes int64
	released bool
}

func newRetainedByteReservation(context *EvaluationContext) *retainedByteReservation {
	return &retainedByteReservation{context: context}
}

// Reserve charges bytes before the corresponding retained allocation. The
// reservation and its owner balance are updated as one serialized operation.
func (r *retainedByteReservation) Reserve(bytes int64) error {
	if r == nil { return ErrEvaluationByteLimit }
	if bytes < 0 { return fmt.Errorf("negative retained reservation: %d", bytes) }
	r.mu.Lock()
	if r.released { r.mu.Unlock(); return fmt.Errorf("retained byte reservation already released") }
	if bytes == 0 { r.mu.Unlock(); return nil }
	if r.context == nil { r.mu.Unlock(); return ErrEvaluationByteLimit }
	const maxInt64 = int64(^uint64(0) >> 1)
	if r.bytes > maxInt64-bytes { r.mu.Unlock(); return fmt.Errorf("retained byte reservation overflow") }
	context := r.context
	before := context.BytesConsumed()
	// Use the combined admission primitive even for a byte-only token.
	// It commits neither budget dimension when the byte limit rejects the
	// reservation, keeping failed callback admission at zero net consumption.
	if err := context.consumeResources(0, bytes); err != nil { r.mu.Unlock(); return err }
	r.bytes += bytes
	r.mu.Unlock()
	notifyRetainedByteReservationRelease(retainedByteReservationReleaseObservation{
		operation: "reserve", reservation: r, context: context, bytes: bytes,
		before: before, after: context.BytesConsumed(), callsite: retainedByteReservationCallsite(),
	})
	return nil
}

// Transfer moves the complete retained charge to a new evaluation context.
// The destination is charged first, so a failed transfer leaves the original
// reservation and its owner unchanged.
func (r *retainedByteReservation) Transfer(context *EvaluationContext) error {
	if r == nil || context == nil { return ErrEvaluationByteLimit }
	r.mu.Lock()
	if r.released { r.mu.Unlock(); return fmt.Errorf("retained byte reservation already released") }
	if r.context == context { r.mu.Unlock(); return nil }
	oldContext, bytes := r.context, r.bytes
	oldBefore, newBefore := contextBytesConsumed(oldContext), context.BytesConsumed()
	if bytes > 0 && oldContext != nil {
		if err := oldContext.transferBytesTo(context, bytes); err != nil {
			r.mu.Unlock()
			return fmt.Errorf("transfer retained byte reservation: %w", err)
		}
	} else if bytes > 0 {
		if err := context.consumeBytes(bytes); err != nil {
			r.mu.Unlock()
			return err
		}
	}
	r.context = context
	r.mu.Unlock()
	if oldContext != nil {
		notifyRetainedByteReservationRelease(retainedByteReservationReleaseObservation{
			operation: "transfer-out", reservation: r, context: oldContext, bytes: bytes,
			before: oldBefore, after: contextBytesConsumed(oldContext),
		})
	}
	notifyRetainedByteReservationRelease(retainedByteReservationReleaseObservation{
		operation: "transfer-in", reservation: r, context: context, bytes: bytes,
		before: newBefore, after: context.BytesConsumed(),
	})
	return nil
}

// TransferAndReserve atomically moves this token to context and adds bytes.
// The destination must admit the complete retained balance plus the
// incremental charge before the token owner or balance is changed.
func (r *retainedByteReservation) TransferAndReserve(context *EvaluationContext, bytes int64) error {
	if r == nil || context == nil { return ErrEvaluationByteLimit }
	if bytes < 0 { return fmt.Errorf("negative retained reservation: %d", bytes) }
	r.mu.Lock()
	if r.released { r.mu.Unlock(); return fmt.Errorf("retained byte reservation already released") }
	const maxInt64 = int64(^uint64(0) >> 1)
	if r.bytes > maxInt64-bytes { r.mu.Unlock(); return fmt.Errorf("retained byte reservation overflow") }
	oldContext, oldBytes := r.context, r.bytes
	total := oldBytes + bytes
	oldBefore, newBefore := contextBytesConsumed(oldContext), context.BytesConsumed()
	if oldContext == context {
		if bytes > 0 {
			if err := context.consumeResources(0, bytes); err != nil { r.mu.Unlock(); return err }
		}
	} else if oldContext != nil {
		if total > 0 {
			if err := context.consumeBytes(total); err != nil { r.mu.Unlock(); return err }
		}
		if oldBytes > 0 && !oldContext.releaseBytes(oldBytes) {
			cause := fmt.Errorf("transfer and reserve retained bytes: source reservation refund failed")
			if total > 0 && !context.releaseBytes(total) {
				r.mu.Unlock()
				return retainRetainedReservationRollback(context, total, fmt.Errorf("%w; destination rollback failed", cause))
			}
			r.mu.Unlock()
			return cause
		}
	} else if total > 0 {
		if err := context.consumeBytes(total); err != nil { r.mu.Unlock(); return err }
	}
	r.context, r.bytes = context, total
	r.mu.Unlock()
	if oldContext != nil && oldContext != context {
		notifyRetainedByteReservationRelease(retainedByteReservationReleaseObservation{
			operation: "transfer-out", reservation: r, context: oldContext, bytes: oldBytes,
			before: oldBefore, after: contextBytesConsumed(oldContext),
		})
	}
	operation := "transfer-in"
	if oldContext == context { operation = "reserve-via-transfer" }
	notifyRetainedByteReservationRelease(retainedByteReservationReleaseObservation{
		operation: operation, reservation: r, context: context, bytes: total,
		before: newBefore, after: context.BytesConsumed(),
	})
	return nil
}

// ReleaseBytes refunds part of this token's balance without releasing the
// token itself. It is used when a retained structure shrinks while its owner
// remains alive. A failed or oversized refund leaves both balances unchanged.
func (r *retainedByteReservation) ReleaseBytes(bytes int64) error {
	if r == nil { return fmt.Errorf("nil retained byte reservation") }
	if bytes < 0 { return fmt.Errorf("negative retained reservation release: %d", bytes) }
	r.mu.Lock()
	if r.released { r.mu.Unlock(); return fmt.Errorf("retained byte reservation already released") }
	if bytes == 0 { r.mu.Unlock(); return nil }
	if bytes > r.bytes {
		r.mu.Unlock()
		return fmt.Errorf("retained reservation release %d exceeds owned bytes %d", bytes, r.bytes)
	}
	if r.context == nil { r.mu.Unlock(); return ErrEvaluationByteLimit }
	context := r.context
	before, after, released := context.releaseBytesWithBalance(bytes)
	if !released {
		r.mu.Unlock()
		return fmt.Errorf(
			"evaluation context byte balance is smaller than retained reservation refund (balance=%d, release=%d)",
			before, bytes,
		)
	}
	r.bytes -= bytes
	r.mu.Unlock()
	notifyRetainedByteReservationRelease(retainedByteReservationReleaseObservation{
		operation: "release-bytes", reservation: r, context: context, bytes: bytes,
		before: before, after: after,
	})
	return nil
}

// ReserveSchema applies the deterministic table-schema estimate.
func (r *retainedByteReservation) ReserveSchema(columns int64, operation string) error {
	const bytesPerColumn int64 = 64
	if columns < 0 || columns > int64(^uint64(0)>>1)/bytesPerColumn {
		return fmt.Errorf("%s size overflow", operation)
	}
	if err := r.Reserve(columns * bytesPerColumn); err != nil {
		return fmt.Errorf("%s: %w", operation, err)
	}
	return nil
}

// Context reports the context currently charged by this token.
func (r *retainedByteReservation) Context() *EvaluationContext {
	if r == nil { return nil }
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.context
}

// Bytes reports the exact amount currently owned by this reservation.
func (r *retainedByteReservation) Bytes() int64 {
	if r == nil { return 0 }
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.bytes
}

// DetachBytes relinquishes ownership of exactly bytes while leaving the
// context's aggregate charge untouched. The remaining balance stays owned by
// this token and can still be transferred or released. Detaching the complete
// balance closes the token, matching Detach's terminal lifecycle semantics.
func (r *retainedByteReservation) DetachBytes(bytes int64) error {
	if r == nil {
		return fmt.Errorf("nil retained byte reservation")
	}
	if bytes < 0 {
		return fmt.Errorf("negative retained reservation detach: %d", bytes)
	}
	r.mu.Lock()
	if r.released {
		r.mu.Unlock()
		return fmt.Errorf("retained byte reservation already released")
	}
	if bytes > r.bytes {
		r.mu.Unlock()
		return fmt.Errorf("retained reservation detach %d exceeds owned bytes %d", bytes, r.bytes)
	}
	if bytes == 0 {
		r.mu.Unlock()
		return nil
	}
	context := r.context
	before := contextBytesConsumed(context)
	r.bytes -= bytes
	if r.bytes == 0 {
		r.released = true
		r.context = nil
	}
	r.mu.Unlock()
	notifyRetainedByteReservationRelease(retainedByteReservationReleaseObservation{
		operation: "detach-bytes", reservation: r, context: context, bytes: bytes,
		before: before, after: contextBytesConsumed(context),
	})
	return nil
}

// Detach transfers the reservation's existing charge to a longer-lived
// owner (for example, an emitted output value). The context remains charged,
// but this token no longer owns the bytes and cannot be reused.
func (r *retainedByteReservation) Detach() {
	if r == nil { return }
	r.mu.Lock()
	if r.released { r.mu.Unlock(); return }
	context := r.context
	bytes := r.bytes
	before := contextBytesConsumed(context)
	r.released = true
	r.bytes = 0
	r.context = nil
	r.mu.Unlock()
	notifyRetainedByteReservationRelease(retainedByteReservationReleaseObservation{
		operation: "detach", reservation: r, context: context, bytes: bytes,
		before: before, after: contextBytesConsumed(context),
	})
}

// transferRetainedReservations moves a set of independently-owned tokens
// as one accounting operation. Join's retained index, build snapshot, probe
// cache and unpublished output are published from the same evaluation turn;
// moving them one by one could leave a mixed-owner iterator when a later
// token cannot fit in the destination context.
func transferRetainedReservations(reservations []*retainedByteReservation, context *EvaluationContext) error {
	if context == nil {
		return ErrEvaluationByteLimit
	}
	locked := make([]*retainedByteReservation, 0, len(reservations))
	seen := make(map[*retainedByteReservation]struct{}, len(reservations))
	for _, reservation := range reservations {
		if reservation == nil {
			continue
		}
		if _, ok := seen[reservation]; ok {
			continue
		}
		seen[reservation] = struct{}{}
		locked = append(locked, reservation)
	}
	// Every multi-token handoff must acquire token mutexes in the same order.
	// Callers can discover overlapping retained state through different
	// iterator roots, so preserving traversal order here can deadlock when two
	// concurrent handoffs visit the same tokens in opposite orders.
	sort.Slice(locked, func(i, j int) bool {
		return reflect.ValueOf(locked[i]).Pointer() < reflect.ValueOf(locked[j]).Pointer()
	})
	for _, reservation := range locked {
		reservation.mu.Lock()
	}
	unlock := func() {
		for i := len(locked) - 1; i >= 0; i-- {
			locked[i].mu.Unlock()
		}
		locked = nil
	}
	defer unlock()

	const maxInt64 = int64(^uint64(0) >> 1)
	sourceBytes := make(map[*EvaluationContext]int64)
	type transferObservation struct {
		reservation  *retainedByteReservation
		source       *EvaluationContext
		bytes        int64
		sourceBefore int64
		sourceAfter  int64
	}
	transfers := make([]transferObservation, 0, len(locked))
	sourceBefore := make(map[*EvaluationContext]int64)
	destinationBefore := context.BytesConsumed()
	for _, reservation := range locked {
		if reservation.released || reservation.bytes == 0 {
			continue
		}
		if reservation.context == nil {
			return fmt.Errorf("retained reservation has bytes without an owner context")
		}
		owner := reservation.context
		if owner == context {
			continue
		}
		if sourceBytes[owner] > maxInt64-reservation.bytes {
			return fmt.Errorf("retained reservation transfer size overflow")
		}
		if _, ok := sourceBefore[owner]; !ok {
			sourceBefore[owner] = owner.BytesConsumed()
		}
		sourceBytes[owner] += reservation.bytes
		transfers = append(transfers, transferObservation{
			reservation: reservation,
			source: owner,
			bytes: reservation.bytes,
			sourceBefore: sourceBefore[owner],
		})
	}
	if err := context.transferBytesFromMany(sourceBytes); err != nil {
		return fmt.Errorf("transfer retained reservations: %w", err)
	}
	for _, reservation := range locked {
		if !reservation.released {
			reservation.context = context
		}
	}
	destinationAfter := context.BytesConsumed()
	sourceAfter := make(map[*EvaluationContext]int64, len(sourceBefore))
	for source := range sourceBefore {
		sourceAfter[source] = source.BytesConsumed()
	}
	for i := range transfers {
		transfers[i].sourceAfter = sourceAfter[transfers[i].source]
	}
	unlock()

	// Emit per-token events only after releasing token locks. The aggregate
	// context balances are repeated for tokens sharing an owner so a trace can
	// reconcile each token's move with the atomic batch totals.
	for _, transfer := range transfers {
		notifyRetainedByteReservationRelease(retainedByteReservationReleaseObservation{
			operation: "batch-transfer-out",
			reservation: transfer.reservation,
			context: transfer.source,
			bytes: transfer.bytes,
			before: transfer.sourceBefore,
			after: transfer.sourceAfter,
			callsite: "transferRetainedReservations",
		})
		notifyRetainedByteReservationRelease(retainedByteReservationReleaseObservation{
			operation: "batch-transfer-in",
			reservation: transfer.reservation,
			context: context,
			bytes: transfer.bytes,
			before: destinationBefore,
			after: destinationAfter,
			callsite: "transferRetainedReservations",
		})
	}
	return nil
}

type retainedByteReservationReleaseObservation struct {
	operation   string
	callsite    string
	reservation *retainedByteReservation
	context     *EvaluationContext
	bytes       int64
	before      int64
	after       int64
	err         error
}

var retainedByteReservationReleaseObserver struct {
	sync.RWMutex
	fn func(retainedByteReservationReleaseObservation)
}

func setRetainedByteReservationReleaseObserver(observer func(retainedByteReservationReleaseObservation)) func() {
	retainedByteReservationReleaseObserver.Lock()
	previous := retainedByteReservationReleaseObserver.fn
	retainedByteReservationReleaseObserver.fn = observer
	retainedByteReservationReleaseObserver.Unlock()
	return func() {
		retainedByteReservationReleaseObserver.Lock()
		retainedByteReservationReleaseObserver.fn = previous
		retainedByteReservationReleaseObserver.Unlock()
	}
}

func contextBytesConsumed(context *EvaluationContext) int64 {
	if context == nil { return 0 }
	return context.BytesConsumed()
}

// retainedByteReservationCallsite identifies the allocation site for a new token.
// It is captured only when the diagnostic observer is installed.
func retainedByteReservationCallsite() string {
	retainedByteReservationReleaseObserver.RLock()
	observed := retainedByteReservationReleaseObserver.fn != nil
	retainedByteReservationReleaseObserver.RUnlock()
	if !observed { return "" }
	var pcs [16]uintptr
	// Skip this helper and reservation wrapper methods, then retain several
	// caller frames. The allocation line alone is always validatingTableIterator.Next;
	// the outer frames distinguish otherwise identical validator instances.
	n := stdRuntime.Callers(2, pcs[:])
	frames := stdRuntime.CallersFrames(pcs[:n])
	var callers []string
	for len(callers) < 5 {
		frame, more := frames.Next()
		if !strings.Contains(frame.Function, ").Reserve") {
			callers = append(callers, fmt.Sprintf("%s:%d", frame.File, frame.Line))
		}
		if !more {
			break
		}
	}
	if len(callers) == 0 {
		return "unknown"
	}
	return strings.Join(callers, " <- ")
}

func notifyRetainedByteReservationRelease(observation retainedByteReservationReleaseObservation) {
	retainedByteReservationReleaseObserver.RLock()
	observer := retainedByteReservationReleaseObserver.fn
	retainedByteReservationReleaseObserver.RUnlock()
	if observer != nil {
		observer(observation)
	}
}

// Release returns only this token's charges. It is safe for concurrent and
// repeated calls; a token cannot be reused after release.
func (r *retainedByteReservation) Release() error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	if r.released {
		r.mu.Unlock()
		return nil
	}
	context := r.context
	bytes := r.bytes
	before, after := int64(0), int64(0)
	var releaseErr error
	released := true
	if context != nil {
		before, after, released = context.releaseBytesWithBalance(bytes)
	}
	if !released {
		// Keep the token live and intact: the caller may retry after the
		// aggregate accounting inconsistency has been repaired. Include the
		// atomic balance snapshot so a repeated failure distinguishes a stale
		// owner token from an intervening refund of the same context.
		releaseErr = fmt.Errorf(
			"evaluation context byte balance is smaller than retained reservation release (balance=%d, release=%d)",
			before, bytes,
		)
	} else {
		r.released = true
		r.bytes = 0
		r.context = nil
	}
	r.mu.Unlock()
	notifyRetainedByteReservationRelease(retainedByteReservationReleaseObservation{
		operation: "release", reservation: r, context: context, bytes: bytes, before: before, after: after, err: releaseErr,
	})
	return releaseErr
}

// reserveTableConversionBytesWithReservation accounts only allocations owned
// by an eager conversion. The caller detaches the token when publishing its
// result and releases it on every failed path.
func reserveTableConversionBytesWithReservation(reservation *retainedByteReservation, rows, columns int64, function string) error {
	if rows <= 0 || columns < 0 { return nil }
	const rowOverhead int64 = 64
	const valueSize int64 = 24
	if columns > (int64(^uint64(0)>>1)-rowOverhead)/valueSize {
		return fmt.Errorf("%s output size overflow", function)
	}
	perRow := rowOverhead + columns*valueSize
	if rows > int64(^uint64(0)>>1)/perRow {
		return fmt.Errorf("%s output size overflow", function)
	}
	if err := reservation.Reserve(rows*perRow); err != nil { return fmt.Errorf("%s output allocation: %w", function, err) }
	return nil
}

func reserveTableResultSlotsWithReservation(reservation *retainedByteReservation, rows int64, operation string) error {
	if rows <= 0 { return nil }
	const slotBytes int64 = 24
	if rows > int64(^uint64(0)>>1)/slotBytes {
		return fmt.Errorf("%s result slot size overflow", operation)
	}
	if err := reservation.Reserve(rows * slotBytes); err != nil {
		return fmt.Errorf("%s result slots: %w", operation, err)
	}
	return nil
}


 
// releaseReservationAndJoin reports cleanup failures without discarding the
// operation error. Callers with named results can invalidate unpublished
// values when this helper updates resultErr.
func releaseReservationAndJoin(reservation *retainedByteReservation, operation string, resultErr *error) {
	if reservation == nil || resultErr == nil {
		return
	}
	if err := reservation.Release(); err != nil {
		cleanupErr := fmt.Errorf("%s: %w", operation, err)
		if *resultErr == nil {
			*resultErr = cleanupErr
		} else {
			*resultErr = errors.Join(*resultErr, cleanupErr)
		}
	}
}

 // releaseReservationAndInvalidate clears an unpublished result whenever
 // releasing its staging reservation fails. Returning a usable-looking value
 // alongside a cleanup error would let callers accidentally publish a value
 // whose ownership transition did not complete.
 func releaseReservationAndInvalidate(reservation *retainedByteReservation, operation string, resultErr *error, invalidate func()) {
 	releaseReservationAndJoin(reservation, operation, resultErr)
 	if resultErr != nil && *resultErr != nil && invalidate != nil {
 		invalidate()
 	}
 }


// releaseReservationError joins a reservation cleanup failure with the
// operation error that caused the cleanup. It is useful for short-lived
// scratch reservations whose cleanup must complete before returning.
func releaseReservationError(reservation *retainedByteReservation, operation string, operationErr error) error {
	if reservation == nil {
		return operationErr
	}
	if err := reservation.Release(); err != nil {
		cleanupErr := fmt.Errorf("%s: %w", operation, err)
		if operationErr == nil {
			return cleanupErr
		}
		return errors.Join(operationErr, cleanupErr)
	}
	return operationErr
}

 // releaseRetainedReservations releases a stack of independently
 // owned reservations in reverse acquisition order. It attempts every token
 // even after a prior release fails and preserves all cleanup errors.
func releaseRetainedReservations(reservations []*retainedByteReservation, operation string) error {
	var cleanupErr error
	pending := make([]*retainedByteReservation, 0)
	for i := len(reservations) - 1; i >= 0; i-- {
		if reservations[i] == nil {
			continue
		}
		if err := reservations[i].Release(); err != nil {
			pending = append(pending, reservations[i])
			cleanupErr = errors.Join(cleanupErr, fmt.Errorf("%s reservation %d release: %w", operation, i, err))
		}
	}
	return retainTableReservationCleanup(operation, cleanupErr, pending...)
}


// RetryableTableCleanupError is returned when an operation cannot finish
// releasing retained table resources. The error keeps ownership of every
// reservation whose refund is still pending. Call RetryCleanup again after
// repairing the underlying accounting condition.
type RetryableTableCleanupError interface {
	error
	RetryCleanup() error
}

type retryableTableCleanupError struct {
	mu           sync.Mutex
	cause        error
	operation    string
	reservations []*retainedByteReservation
}

func (e *retryableTableCleanupError) Error() string {
	if e == nil {
		return "<nil>"
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cause == nil {
		return "retryable table cleanup pending"
	}
	return e.cause.Error()
}

func (e *retryableTableCleanupError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.cause
}

// RetryCleanup retries all pending refunds. Tokens that still fail remain
// attached to this same error value; successfully released tokens are dropped.
func (e *retryableTableCleanupError) RetryCleanup() error {
	if e == nil {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	pending := make([]*retainedByteReservation, 0, len(e.reservations))
	var retryErr error
	for i := len(e.reservations) - 1; i >= 0; i-- {
		reservation := e.reservations[i]
		if reservation == nil {
			continue
		}
		if err := reservation.Release(); err != nil {
			pending = append(pending, reservation)
			retryErr = errors.Join(retryErr, fmt.Errorf("%s reservation %d retry: %w", e.operation, i, err))
		}
	}
	e.reservations = pending
	return retryErr
}

func retainTableReservationCleanup(operation string, cause error, reservations ...*retainedByteReservation) error {
	pending := make([]*retainedByteReservation, 0, len(reservations))
	for _, reservation := range reservations {
		if reservation != nil {
			pending = append(pending, reservation)
		}
	}
	if len(pending) == 0 {
		return cause
	}
	if cause == nil {
		cause = fmt.Errorf("%s: retained table cleanup remains pending", operation)
	}
	return &retryableTableCleanupError{
		cause:        cause,
		operation:    operation,
		reservations: pending,
	}
}

 
// retainRetainedReservationRollback preserves ownership of a destination
// admission when a failed handoff cannot refund it immediately. The returned
// error exposes RetryCleanup so callers can retry that exact refund later.
func retainRetainedReservationRollback(context *EvaluationContext, bytes int64, cause error) error {
	if context == nil || bytes <= 0 {
		return cause
	}
	pending := &retainedByteReservation{context: context, bytes: bytes}
	return retainTableReservationCleanup("retained reservation transfer rollback", cause, pending)
}
