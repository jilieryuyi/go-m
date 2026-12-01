package runtime

import "fmt"

// ListIterator traverses a finite M list in source order without materializing it.
// Each call to Next forces at most the next item; callers may stop early.
type ListIterator struct {
	list Value
	context *EvaluationContext
	length int64
	index int64
	dynamic bool
}

// NewListIterator creates an iterator over a list. It does not evaluate elements.
func NewListIterator(list Value, context *EvaluationContext) (*ListIterator, error) {
	dynamic := list.listGenerator != nil
	length, ok := int64(0), true
	if !dynamic { length, ok = list.ListLength() }
	if !ok && !dynamic { return nil, fmt.Errorf("%w: iterator expects a list", ErrTypeMismatch) }
	if context == nil { context = NewEvaluationContext() }
	return &ListIterator{list:list, context:context, length:length, dynamic:dynamic}, nil
}

// Next returns the next value, false at end, or an evaluation/cancellation error.
func (it *ListIterator) Next() (Value, bool, error) {
	if it == nil || (!it.dynamic && it.index >= it.length) { return Value{}, false, nil }
	if err := it.context.HostContext().Err(); err != nil { return Value{}, false, err }
	value, err := it.list.ListItem(it.context, it.index)
	if err == ErrListIndexOutOfRange && it.dynamic { return Value{}, false, nil }
	if err != nil { return Value{}, false, fmt.Errorf("list item %d: %w", it.index, err) }
	it.index++
	return value, true, nil
}

// Remaining reports the number of items not yet requested.
func (it *ListIterator) Remaining() int64 {
	if it == nil { return 0 }
	if it.dynamic { return -1 }
	return it.length-it.index
}
