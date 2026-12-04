package runtime

import (
	"errors"
	"fmt"
)

// tableTransformRows implements Table.TransformRows as a memoized lazy list.
// The source iterator is opened on first demand, not when the expression is
// evaluated. Generator memoization makes indexed reads repeatable.
func tableTransformRows(args []Value, ctx *EvaluationContext) (Value, error) {
	if len(args) != 2 || args[0].Kind() != KindTable || args[1].Kind() != KindFunction {
		return Value{}, fmt.Errorf("Table.TransformRows expects a table and a function: %w", ErrTypeMismatch)
	}
	if ctx == nil {
		ctx = NewEvaluationContext()
	}
	table, _ := args[0].Table()
	generator := &listGeneratorData{}
	var iterator TableRowIterator
	var closed bool
	var closeErr error
	var pendingRow *Value
	pendingRowCharged := false

	openIterator := func() error {
		if iterator != nil {
			return nil
		}
		opened, err := table.Iterate()
		if err != nil {
			return err
		}
		iterator = opened
		return nil
	}
	closeIterator := func() error {
		if closed || iterator == nil {
			return closeErr
		}
		closed = true
		closeErr = iterator.Close()
		return closeErr
	}

	generator.next = func(callCtx *EvaluationContext, index int64) (Value, bool, error) {
		if callCtx == nil {
			callCtx = NewEvaluationContext()
		}
		if err := callCtx.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
		if err := openIterator(); err != nil {
			return Value{}, false, fmt.Errorf("Table.TransformRows open: %w", err)
		}

		if pendingRow == nil {
			row, ok, nextErr := iterator.Next(callCtx)
			if nextErr != nil {
				wrapped := fmt.Errorf("Table.TransformRows row %d: %w", index, nextErr)
				if isTransientEvaluationError(nextErr) {
					return Value{}, false, wrapped
				}
				return Value{}, false, errors.Join(wrapped, closeIterator())
			}
			if !ok {
				if err := closeIterator(); err != nil {
					return Value{}, false, fmt.Errorf("Table.TransformRows close: %w", err)
				}
				return Value{}, false, nil
			}
			pendingRow = &row
		}

		if !pendingRowCharged {
			if err := callCtx.consumeRows(1); err != nil {
				if isTransientEvaluationError(err) {
					return Value{}, false, err
				}
				pendingRow = nil
				return Value{}, false, errors.Join(fmt.Errorf("Table.TransformRows row %d budget: %w", index, err), closeIterator())
			}
			pendingRowCharged = true
		}
		result, transformErr := invokeMFunction(args[1], []Value{*pendingRow}, callCtx)
		if transformErr != nil {
			wrapped := fmt.Errorf("Table.TransformRows row %d transformation: %w", index, transformErr)
			if isTransientEvaluationError(transformErr) {
				return Value{}, false, wrapped
			}
			pendingRow = nil
			pendingRowCharged = false
			return Value{}, false, errors.Join(wrapped, closeIterator())
		}
		pendingRow = nil
		pendingRowCharged = false
		return result, true, nil
	}
	return Value{kind: KindList, listGenerator: generator}, nil
}
