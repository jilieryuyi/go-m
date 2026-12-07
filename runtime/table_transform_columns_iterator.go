package runtime

import (
	"errors"
	"fmt"
)

// transformColumnsTableIterator keeps per-row cell progress. Unlike a generic
// whole-row transform, it never replays callbacks for cells that completed
// before a later cell returned a transient error.
type transformColumnsTableIterator struct {
	inner TableRowIterator
	operations map[string]TableColumnTransform
	defaultTransform Value
	missingNames []string

	index int
	pendingRow Value
	hasPendingRow bool
	fields []RecordField
	fieldsReady bool
	fieldIndex int
	pendingResult Value
	hasPendingResult bool

	closed bool
	closeErr error
	terminalErr error
}

func (it *transformColumnsTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if context == nil { context = NewEvaluationContext() }
	if err := context.HostContext().Err(); err != nil { return Value{}, false, err }
	if it.closed { return Value{}, false, tableIteratorClosedError(it.terminalErr, it.closeErr) }

	if !it.hasPendingRow {
		row, ok, err := it.inner.Next(context)
		if err != nil {
			if isTransientEvaluationError(err) { return Value{}, false, err }
			return Value{}, false, it.finish(err)
		}
		if !ok {
			if err := it.Close(); err != nil {
				it.terminalErr = err
				return Value{}, false, err
			}
			return Value{}, false, nil
		}
		it.pendingRow = row
		it.hasPendingRow = true
	}
	if err := context.HostContext().Err(); err != nil { return Value{}, false, err }

	workingSet := newTableWorkingSet(context)
	if err := workingSet.Reserve(64); err != nil {
		return Value{}, false, it.fail(fmt.Errorf("Table.TransformColumns row %d working set: %w", it.index, err))
	}
	defer workingSet.Release()

	if !it.fieldsReady {
		fields, err := it.pendingRow.FieldsWithContext(context)
		if err != nil {
			wrapped := fmt.Errorf("Table.TransformColumns row %d fields: %w", it.index, err)
			if isTransientEvaluationError(err) { return Value{}, false, wrapped }
			return Value{}, false, it.finish(wrapped)
		}
		for _, name := range it.missingNames {
			fields = append(fields, RecordField{Name: name, Value: NullValue()})
		}
		it.fields = fields
		it.fieldsReady = true
		// The final lazy field may have completed while canceling the caller.
		// Commit the materialized field snapshot before returning so retry
		// neither forces the record again nor starts column callbacks early.
		if err := context.HostContext().Err(); err != nil { return Value{}, false, err }
	}

	for it.fieldIndex < len(it.fields) {
		field := &it.fields[it.fieldIndex]
		operation, selected := it.operations[field.Name]
		transform := it.defaultTransform
		if selected { transform = operation.Function }
		if transform.Kind() == KindInvalid || transform.Kind() == KindNull {
			it.fieldIndex++
			continue
		}

		value, err := invokeMFunctionWithBudgetedArg(transform, field.Value, context, "Table.TransformColumns")
		if err != nil {
			wrapped := fmt.Errorf("Table.TransformColumns row %d column %q: %w", it.index, field.Name, err)
			if isTransientEvaluationError(err) { return Value{}, false, wrapped }
			return Value{}, false, it.finish(wrapped)
		}
		// Commit the cell result and advance the cursor before observing
		// cancellation. A callback that completed successfully must not be
		// replayed merely because cancellation arrived immediately afterward.
		field.Value = value
		it.fieldIndex++
		if err := context.HostContext().Err(); err != nil { return Value{}, false, err }
	}

	if !it.hasPendingResult {
		result, err := RecordValue(it.fields...)
		if err != nil { return Value{}, false, it.finish(err) }
		it.pendingResult = result
		it.hasPendingResult = true
	}
	if err := context.HostContext().Err(); err != nil { return Value{}, false, err }

	result := it.pendingResult
	it.pendingResult = Value{}
	it.hasPendingResult = false
	it.pendingRow = Value{}
	it.hasPendingRow = false
	it.fields = nil
	it.fieldsReady = false
	it.fieldIndex = 0
	it.index++
	return result, true, nil
}

func (it *transformColumnsTableIterator) fail(err error) error {
	if isTransientEvaluationError(err) { return err }
	return it.finish(err)
}

func (it *transformColumnsTableIterator) finish(err error) error {
	closeErr := it.Close()
	if closeErr != nil { err = errors.Join(err, fmt.Errorf("iterator close: %w", closeErr)) }
	it.terminalErr = err
	return err
}

func (it *transformColumnsTableIterator) Close() error {
	it.pendingRow = Value{}
	it.hasPendingRow = false
	it.fields = nil
	it.fieldsReady = false
	it.fieldIndex = 0
	it.pendingResult = Value{}
	it.hasPendingResult = false
	it.operations = nil
	it.defaultTransform = Value{}
	it.missingNames = nil
	return closeTableIteratorOnce(&it.inner, &it.closed, &it.closeErr)
}
