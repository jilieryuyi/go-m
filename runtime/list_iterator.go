package runtime

import (
	"errors"
	"fmt"
)

// ListIterator traverses a finite M list in source order without materializing it.
// Each call to Next forces at most the next item; callers may stop early.
// A ListIterator cursor is single-consumer and must not be advanced concurrently.
// Separate iterators over the same immutable list may be used concurrently; for
// dynamic lists, the shared generator serializes and memoizes indexed production.
type ListIterator struct {
	list      Value
	context   *EvaluationContext
	length    int64
	index     int64
	dynamic   bool
	exhausted bool
	closed    bool
}

// NewListIterator creates an iterator over a list. It does not evaluate elements.
func NewListIterator(list Value, context *EvaluationContext) (*ListIterator, error) {
	if !list.listBackingValid() {
		return nil, fmt.Errorf("%w: iterator expects a list", ErrTypeMismatch)
	}
	dynamic := list.listGenerator != nil
	length, ok := int64(0), true
	if !dynamic {
		length, ok = list.ListLength()
	}
	if !ok && !dynamic {
		return nil, fmt.Errorf("%w: iterator expects a list", ErrTypeMismatch)
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	return &ListIterator{list: list, context: context, length: length, dynamic: dynamic}, nil
}

// Next returns the next value using the context supplied at construction.
func (it *ListIterator) Next() (Value, bool, error) {
	if it == nil {
		return Value{}, false, nil
	}
	return it.NextWithContext(it.context)
}

// NextWithContext returns the next value using the active consumer context.
// This is important for lazy iterator adapters: a list may be constructed in
// one evaluation and consumed later under a different cancellation/budget scope.
func (it *ListIterator) NextWithContext(context *EvaluationContext) (Value, bool, error) {
	return it.nextWithContext(context, false, true, true)
}

// NextWithContextWithoutRowCharge advances an adapter-owned cursor without
// charging an intermediate row. The enclosing adapter charges its published
// output (or its callbacks' explicit work), not every internal pipeline stage.
func (it *ListIterator) NextWithContextWithoutRowCharge(context *EvaluationContext) (Value, bool, error) {
	return it.nextWithContext(context, false, false, true)
}

// NextWithContextCommitCallbackResult is for resumable consumers that retain
// completed producer output before reporting cancellation to their caller.
func (it *ListIterator) NextWithContextCommitCallbackResult(context *EvaluationContext) (Value, bool, error) {
	return it.nextWithContext(context, true, true, true)
}

// NextWithContextCommitCallbackResultWithoutCacheCharge is for adapter-owned
// traversals that must retain a completed callback result across cancellation
// but do not own the generator's persistent memoization cache. The enclosing
// adapter accounts for its published output instead.
func (it *ListIterator) NextWithContextCommitCallbackResultWithoutCacheCharge(context *EvaluationContext) (Value, bool, error) {
	return it.nextWithContext(context, true, true, false)
}

// NextWithContextCommitCallbackResultWithoutRowOrCacheCharge is for a
// pipeline stage that retains completed source callback results across
// cancellation while charging rows and persistent output storage at its own
// boundary. The source cursor is only an internal traversal in this mode.
func (it *ListIterator) NextWithContextCommitCallbackResultWithoutRowOrCacheCharge(context *EvaluationContext) (Value, bool, error) {
	return it.nextWithContext(context, true, false, false)
}

func (it *ListIterator) nextWithContext(context *EvaluationContext, commitCallbackResult bool, chargeRow bool, chargeGeneratorCache bool) (Value, bool, error) {
	if it == nil {
		return Value{}, false, nil
	}
	if context == nil {
		context = it.context
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	// Cancellation takes precedence over closed/exhausted state. This keeps the
	// iterator's consumer contract stable: every operation observes its context.
	if err := context.HostContext().Err(); err != nil {
		return Value{}, false, err
	}
	if it.closed || it.exhausted {
		return Value{}, false, nil
	}
	if !it.dynamic && it.index >= it.length {
		it.finishExhausted()
		return Value{}, false, nil
	}
	beforeRows := context.RowsConsumed()
	var value Value
	var err error
	if commitCallbackResult {
		if chargeGeneratorCache {
			value, err = it.list.listItemWithContextCommitCallbackResult(context, it.index)
		} else {
			value, err = it.list.listItemWithContextCommitCallbackResultTraversal(context, it.index)
		}
	} else {
		value, err = it.list.listItemWithContextMode(context, it.index, true)
	}
	// A generator can be cancelled while producing an item. Do not publish the
	// value or advance this cursor under a cancelled consumer context; the
	// memoized item can be retried by a later context.
	if contextErr := context.HostContext().Err(); contextErr != nil {
		// Preserve the producer's operation context when it already returned
		// an error caused by this cancellation. Otherwise cancellation still
		// takes precedence over a concurrently completed value or failure.
		if err != nil && errors.Is(err, contextErr) {
			return Value{}, false, fmt.Errorf("list item %d: %w", it.index, err)
		}
		return Value{}, false, contextErr
	}
	// Dynamic list implementations may wrap the exhaustion sentinel while
	// adding source/index context. Treat wrapped and unwrapped sentinels alike:
	// exhaustion is not a permanent evaluation failure.
	if errors.Is(err, ErrListIndexOutOfRange) && it.dynamic {
		it.finishExhausted()
		return Value{}, false, nil
	}
	if err != nil {
		return Value{}, false, fmt.Errorf("list item %d: %w", it.index, err)
	}
	// Charge only after the item is available. Producers may consume rows for
	// their own work; only charge an iterator row when the producer did not.
	// If the budget rejects it, keep the cursor unchanged so a later evaluation
	// context can retry this item.
	if chargeRow && (context.RowsConsumed() == beforeRows || (it.dynamic && it.list.listGenerator != nil && it.list.listGenerator.budgetStage)) {
		if err := context.consumeRows(1); err != nil {
			return Value{}, false, fmt.Errorf("list item %d: %w", it.index, err)
		}
	}
	it.index++
	return value, true, nil
}

// finishExhausted releases retained references once the cursor reaches EOF.
// The length/index fields remain available for Remaining and diagnostics.
func (it *ListIterator) finishExhausted() {
	if it == nil || it.exhausted {
		return
	}
	it.exhausted = true
	it.list = Value{}
	it.context = nil
}

// Close releases the iterator's references to its list and construction
// context. It is idempotent; closing one cursor does not close the shared list
// generator or affect independent iterators over the same Value.
func (it *ListIterator) Close() error {
	if it == nil || it.closed {
		return nil
	}
	it.closed = true
	it.exhausted = true
	it.list = Value{}
	it.context = nil
	return nil
}

// Remaining reports the number of items not yet requested.
func (it *ListIterator) Remaining() int64 {
	if it == nil || it.closed {
		return 0
	}
	if it.dynamic {
		if it.exhausted {
			return 0
		}
		return -1
	}
	return it.length - it.index
}
