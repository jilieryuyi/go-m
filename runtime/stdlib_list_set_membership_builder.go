package runtime

import "fmt"

// listSetMembershipBuilder incrementally prepares one later-input membership
// index. It retains the current item until index insertion succeeds, so a
// resource-budget or structural-comparison failure can be retried with a new
// EvaluationContext without consuming the source item twice.
type listSetMembershipBuilder struct {
	iterator   *ListIterator
	set        listValueSet
	pending    Value
	hasPending bool
	itemIndex  int64
	duplicateCursor int
	done       bool
}

func newListSetMembershipBuilder(list Value, context *EvaluationContext) (listSetMembershipBuilder, error) {
	iterator, err := NewListIterator(list, context)
	if err != nil {
		return listSetMembershipBuilder{}, err
	}
	return listSetMembershipBuilder{iterator: iterator}, nil
}

// advance prepares the complete membership index. On error, all successfully
// indexed items and the pending item/cursor remain available for a retry.
func (builder *listSetMembershipBuilder) advance(context *EvaluationContext, operation string, inputIndex int) (bool, error) {
	if builder.done {
		return true, nil
	}
	for {
		if !builder.hasPending {
			item, ok, err := builder.iterator.NextWithContext(context)
			if err != nil {
				return false, fmt.Errorf("List.%s input %d item %d: %w", operation, inputIndex, builder.itemIndex, err)
			}
			if !ok {
				builder.done = true
				return true, nil
			}
			builder.pending = item
			builder.hasPending = true
		}
		if err := builder.set.addWithContextCursor(builder.pending, context,
			fmt.Sprintf("List.%s input %d item %d", operation, inputIndex, builder.itemIndex), &builder.duplicateCursor); err != nil {
			return false, err
		}
		builder.pending = Value{}
		builder.hasPending = false
		builder.itemIndex++
		builder.duplicateCursor = 0
	}
}
