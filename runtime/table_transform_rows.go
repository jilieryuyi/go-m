package runtime

import (
	"errors"
	"fmt"
)

// tableTransformRows implements Table.TransformRows as a memoized lazy list.
// Each source row is passed to the transformation exactly once; list generator
// memoization makes indexed reads and repeated traversals deterministic.
func tableTransformRows(args []Value, ctx *EvaluationContext) (Value, error) {
	if len(args) != 2 || args[0].Kind() != KindTable || args[1].Kind() != KindFunction {
		return Value{}, fmt.Errorf("Table.TransformRows expects a table and a function: %w", ErrTypeMismatch)
	}
	if ctx == nil {
		ctx = NewEvaluationContext()
	}
	table, _ := args[0].Table()
	iterator, err := table.Iterate()
	if err != nil {
		return Value{}, fmt.Errorf("Table.TransformRows: %w", err)
	}

	generator := &listGeneratorData{}
	var closed bool
	var closeErr error
	closeIterator := func() error {
		if closed {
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
			// Cancellation is transient for memoized generators. Keep the
			// iterator open so a later uncanceled consumer can resume.
			return Value{}, false, err
		}
		row, ok, nextErr := iterator.Next(callCtx)
		if nextErr != nil {
			return Value{}, false, errors.Join(fmt.Errorf("Table.TransformRows row %d: %w", index, nextErr), closeIterator())
		}
		if !ok {
			if err := closeIterator(); err != nil {
				return Value{}, false, fmt.Errorf("Table.TransformRows close: %w", err)
			}
			return Value{}, false, nil
		}
		if err := callCtx.consumeRows(1); err != nil {
			return Value{}, false, errors.Join(fmt.Errorf("Table.TransformRows row %d: %w", index, err), closeIterator())
		}
		result, transformErr := invokeMFunction(args[1], []Value{row}, callCtx)
		if transformErr != nil {
			wrapped := fmt.Errorf("Table.TransformRows row %d transformation: %w", index, transformErr)
			if isTransientEvaluationError(transformErr) {
				return Value{}, false, wrapped
			}
			return Value{}, false, errors.Join(wrapped, closeIterator())
		}
		return result, true, nil
	}
	return Value{kind: KindList, listGenerator: generator}, nil
}
