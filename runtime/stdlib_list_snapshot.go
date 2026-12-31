package runtime

import (
	"fmt"
)

// maxDistinctSnapshotDepth bounds recursive container snapshots.
const maxDistinctSnapshotDepth = 256

// distinctSnapshotState is a resumable, single-consumer snapshot cursor. It
// retains the current item/field and completed prefix when evaluation or a
// byte reservation fails, so retrying with a fresh context does not repeat
// successful allocations or force already completed children again.
type distinctSnapshotState struct {
	value       Value
	depth       int
	initialized bool
	done        bool
	result      Value

	listIterator     *ListIterator
	listItems        []Value
	listPending      Value
	hasListPending   bool
	listSlotReserved bool
	listChild        *distinctSnapshotState

	recordFields       []RecordField
	lazyFields         []LazyRecordField
	recordItems        []RecordField
	recordIndex        int
	recordPending      RecordField
	hasRecordPending   bool
	recordSlotReserved bool
	recordChild        *distinctSnapshotState
}

func newDistinctSnapshotState(value Value) *distinctSnapshotState {
	return &distinctSnapshotState{value: value}
}

func snapshotDistinctValue(value Value, context *EvaluationContext) (Value, error) {
	return newDistinctSnapshotState(value).snapshot(context)
}

// abort releases retained iterators and partially built container references
// after the caller has decided that a snapshot cannot be resumed. It must not
// be used for transient budget or cancellation failures.
func (state *distinctSnapshotState) abort() {
	if state == nil {
		return
	}
	if state.listIterator != nil {
		_ = state.listIterator.Close()
		state.listIterator = nil
	}
	if state.listChild != nil {
		state.listChild.abort()
		state.listChild = nil
	}
	if state.recordChild != nil {
		state.recordChild.abort()
		state.recordChild = nil
	}
	state.value = Value{}
	state.result = Value{}
	state.listItems = nil
	state.listPending = Value{}
	state.hasListPending = false
	state.recordFields = nil
	state.lazyFields = nil
	state.recordItems = nil
	state.recordPending = RecordField{}
	state.hasRecordPending = false
	state.done = true
}

func (state *distinctSnapshotState) snapshot(context *EvaluationContext) (Value, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	return state.snapshotAt(context)
}

func (state *distinctSnapshotState) snapshotAt(context *EvaluationContext) (Value, error) {
	if state.done {
		return state.result, nil
	}
	if state.depth > maxDistinctSnapshotDepth {
		return Value{}, fmt.Errorf("List snapshot exceeds maximum nesting depth %d", maxDistinctSnapshotDepth)
	}
	if !state.initialized {
		state.initialized = true
		switch state.value.Kind() {
		case KindList:
			iterator, err := NewListIterator(state.value, context)
			if err != nil {
				return Value{}, err
			}
			state.listIterator = iterator
			state.listItems = make([]Value, 0)
		case KindRecord:
			backing, ok := state.value.recordBackingValue()
			if !ok {
				return Value{}, ErrInvalidEmbeddedDocument
			}
			state.recordFields = backing.record
			state.lazyFields = backing.lazyFields
			state.recordItems = make([]RecordField, 0)
		default:
			state.result = state.value
			state.done = true
			return state.result, nil
		}
	}

	if state.value.Kind() == KindList {
		for {
			if !state.hasListPending {
				item, ok, err := state.listIterator.NextWithContext(context)
				if err != nil {
					return Value{}, fmt.Errorf("list item %d: %w", len(state.listItems), err)
				}
				if !ok {
					state.result = listValueOwned(state.listItems)
					state.done = true
					return state.result, nil
				}
				state.listPending = item
				state.hasListPending = true
			}
			if !state.listSlotReserved {
				if err := reserveListOutputBytesScaled(context, 1, 1, "List snapshot"); err != nil {
					return Value{}, fmt.Errorf("list item %d: %w", len(state.listItems), err)
				}
				state.listSlotReserved = true
			}
			if state.listChild == nil {
				state.listChild = &distinctSnapshotState{value: state.listPending, depth: state.depth + 1}
			}
			copied, err := state.listChild.snapshotAt(context)
			if err != nil {
				return Value{}, fmt.Errorf("list item %d: %w", len(state.listItems), err)
			}
			state.listItems = append(state.listItems, copied)
			state.listPending = Value{}
			state.hasListPending = false
			state.listSlotReserved = false
			state.listChild = nil
		}
	}

	for {
		if !state.hasRecordPending {
			if state.lazyFields != nil {
				if state.recordIndex >= len(state.lazyFields) {
					result, err := recordValueOwned(state.recordItems)
					if err != nil {
						return Value{}, err
					}
					state.result = result
					state.done = true
					return result, nil
				}
				field := state.lazyFields[state.recordIndex]
				state.recordPending = RecordField{Name: field.Name}
			} else {
				if state.recordIndex >= len(state.recordFields) {
					result, err := recordValueOwned(state.recordItems)
					if err != nil {
						return Value{}, err
					}
					state.result = result
					state.done = true
					return result, nil
				}
				state.recordPending = state.recordFields[state.recordIndex]
			}
			state.hasRecordPending = true
		}
		if !state.recordSlotReserved {
			// Snapshot storage is part of the resumable checkpoint. Account for
			// it before forcing a lazy field even when the host has already
			// canceled; the subsequent Force reports cancellation while the
			// reserved prefix remains owned by this snapshot state.
			if err := context.consumeBytesWithoutCancellation(2 * 24); err != nil {
				return Value{}, fmt.Errorf("record field %q: %w", state.recordPending.Name, err)
			}
			if err := context.consumeBytesWithoutCancellation(int64(64 + len(state.recordPending.Name))); err != nil {
				return Value{}, fmt.Errorf("record field %q allocation: %w", state.recordPending.Name, err)
			}
			state.recordSlotReserved = true
		}
		if state.recordChild == nil {
			fieldValue := state.recordPending.Value
			if state.lazyFields != nil {
				forced, forceErr := state.lazyFields[state.recordIndex].Thunk.Force(context)
				if forceErr != nil {
					return Value{}, fmt.Errorf("record field %q: %w", state.recordPending.Name, forceErr)
				}
				fieldValue = forced
			}
			state.recordChild = &distinctSnapshotState{value: fieldValue, depth: state.depth + 1}
		}
		copied, err := state.recordChild.snapshotAt(context)
		if err != nil {
			return Value{}, fmt.Errorf("record field %q: %w", state.recordPending.Name, err)
		}
		state.recordItems = append(state.recordItems, RecordField{Name: state.recordPending.Name, Value: copied})
		state.recordIndex++
		state.recordPending = RecordField{}
		state.hasRecordPending = false
		state.recordSlotReserved = false
		state.recordChild = nil
	}
}
