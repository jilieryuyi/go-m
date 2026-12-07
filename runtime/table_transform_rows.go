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
	var terminalErr error
	var exhausted bool
	transform := args[1]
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
		current := iterator
		iterator = nil
		closeErr = current.Close()
		return closeErr
	}

	generator.next = func(callCtx *EvaluationContext, index int64) (Value, bool, error) {
		if callCtx == nil {
			callCtx = NewEvaluationContext()
		}
		if terminalErr != nil {
			return Value{}, false, terminalErr
		}
		if exhausted { return Value{}, false, nil }
		if err := callCtx.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
		if err := openIterator(); err != nil {
			wrapped := fmt.Errorf("Table.TransformRows open: %w", err)
			if isTransientEvaluationError(err) { return Value{}, false, wrapped }
			terminalErr = wrapped
			return Value{}, false, terminalErr
		}

		if pendingRow == nil {
			row, ok, nextErr := iterator.Next(callCtx)
			if nextErr != nil {
				wrapped := fmt.Errorf("Table.TransformRows row %d: %w", index, nextErr)
				if isTransientEvaluationError(nextErr) {
					return Value{}, false, wrapped
				}
				terminalErr = errors.Join(wrapped, closeIterator())
				return Value{}, false, terminalErr
			}
			if !ok {
				exhausted = true
				if err := closeIterator(); err != nil {
					terminalErr = fmt.Errorf("Table.TransformRows close: %w", err)
					return Value{}, false, terminalErr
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
				terminalErr = errors.Join(fmt.Errorf("Table.TransformRows row %d budget: %w", index, err), closeIterator())
				return Value{}, false, terminalErr
			}
			pendingRowCharged = true
		}
		if err := reserveCallbackArgumentBytes(callCtx, 1, "Table.TransformRows"); err != nil {
			return Value{}, false, err
		}
		result, transformErr := invokeMFunction(transform, []Value{*pendingRow}, callCtx)
		if transformErr != nil {
			wrapped := fmt.Errorf("Table.TransformRows row %d transformation: %w", index, transformErr)
			if isTransientEvaluationError(transformErr) {
				return Value{}, false, wrapped
			}
			pendingRow = nil
			pendingRowCharged = false
			terminalErr = errors.Join(wrapped, closeIterator())
			return Value{}, false, terminalErr
		}
		pendingRow = nil
		pendingRowCharged = false
		return result, true, nil
	}
	return Value{kind: KindList, listGenerator: generator}, nil
}
