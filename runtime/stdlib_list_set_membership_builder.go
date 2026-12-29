package runtime

import (
	"errors"
	"fmt"
)

// listSetMembershipBuilder incrementally prepares one later-input membership
// index. It retains the current item until index insertion succeeds, so a
// transient resource-budget or structural-comparison failure can be retried
// with a new EvaluationContext without consuming the source item twice.
// Permanent failures are retained and returned by every subsequent advance.
var errListSetMembershipBuilderClosed = errors.New("list set membership builder is closed")

type listSetMembershipBuilder struct {
	iterator        *ListIterator
	set             listValueSet
	pending         Value
	hasPending      bool
	itemIndex       int64
	duplicateCursor int
	done            bool
	closed          bool
	terminalErr     error
}

func newListSetMembershipBuilder(list Value, context *EvaluationContext) (listSetMembershipBuilder, error) {
	iterator, err := NewListIterator(list, context)
	if err != nil {
		return listSetMembershipBuilder{}, err
	}
	return listSetMembershipBuilder{iterator: iterator}, nil
}

// advance prepares the complete membership index. Transient errors preserve
// successfully indexed items and the pending item/cursor for a later retry;
// permanent errors become sticky terminal state.
func (builder *listSetMembershipBuilder) advance(context *EvaluationContext, operation string, inputIndex int) (bool, error) {
	if builder.terminalErr != nil {
		return false, builder.terminalErr
	}
	if builder.closed {
		return false, fmt.Errorf("List.%s input %d: %w", operation, inputIndex, errListSetMembershipBuilderClosed)
	}
	if builder.done {
		return true, nil
	}
	for {
		if !builder.hasPending {
			item, ok, err := builder.iterator.NextWithContext(context)
			if err != nil {
				wrapped := fmt.Errorf("List.%s input %d item %d: %w", operation, inputIndex, builder.itemIndex, err)
				if isTransientEvaluationError(err) { return false, wrapped }
				builder.terminalErr = errors.Join(wrapped, builder.close(operation, inputIndex))
				return false, builder.terminalErr
			}
			if !ok {
				if builder.iterator != nil {
					closeErr := builder.iterator.Close()
					builder.iterator = nil
					if closeErr != nil {
						builder.closed = true
						builder.releaseRetainedState()
						builder.terminalErr = fmt.Errorf("List.%s input %d iterator close: %w", operation, inputIndex, closeErr)
						return false, builder.terminalErr
					}
				}
				builder.done = true
				return true, nil
			}
			builder.pending = item
			builder.hasPending = true
		}
		if err := builder.set.addWithContextCursor(builder.pending, context,
			fmt.Sprintf("List.%s input %d item %d", operation, inputIndex, builder.itemIndex), &builder.duplicateCursor); err != nil {
			wrapped := fmt.Errorf("List.%s input %d item %d: %w", operation, inputIndex, builder.itemIndex, err)
			if isTransientEvaluationError(err) {
				return false, wrapped
			}
			builder.terminalErr = errors.Join(wrapped, builder.close(operation, inputIndex))
			return false, builder.terminalErr
		}
		builder.pending = Value{}
		builder.hasPending = false
		builder.itemIndex++
		builder.duplicateCursor = 0
	}
}

func (builder *listSetMembershipBuilder) close(operation string, inputIndex int) error {
	if builder == nil {
		return nil
	}
	if builder.closed {
		return nil
	}
	builder.closed = true
	var closeErr error
	if builder.iterator != nil {
		closeErr = builder.iterator.Close()
		builder.iterator = nil
	}
	// Closing a builder ends its ownership of all in-progress state. A
	// completed index must be transferred with takeListSetMembershipIndex
	// before close; close must never silently keep a partial map or pending
	// value alive after cancellation or a permanent failure.
	builder.releaseRetainedState()
	if closeErr != nil {
		return fmt.Errorf("List.%s input %d iterator close: %w", operation, inputIndex, closeErr)
	}
	return nil
}

func (builder *listSetMembershipBuilder) releaseRetainedState() {
	if builder == nil {
		return
	}
	builder.pending = Value{}
	builder.hasPending = false
	builder.duplicateCursor = 0
	builder.set = listValueSet{}
}
