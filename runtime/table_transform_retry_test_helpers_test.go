package runtime

// countingTransformRowsIterator is shared by TransformRows and
// TransformColumns retry-contract tests. It exposes deterministic source
// lifecycle accounting without coupling the tests to a concrete table source.
type countingTransformRowsIterator struct {
	rows []Value
	index int
	onClose func()
	closed bool
}

func (it *countingTransformRowsIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if context != nil {
		if err := context.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
	}
	if it.closed || it.index >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}

func (it *countingTransformRowsIterator) Close() error {
	if it.closed {
		return nil
	}
	it.closed = true
	it.rows = nil
	if it.onClose != nil {
		it.onClose()
	}
	return nil
}

func (it *countingTransformRowsIterator) tableIteratorCleanupPending() bool { return false }
