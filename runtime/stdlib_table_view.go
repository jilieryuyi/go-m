package runtime

import (
	"errors"
	"fmt"

	"github.com/jilieryuyi/go-m/semantic"
)

// tableViewHandlers is the validated, immutable handler snapshot captured by a
// Table.View result. Only handlers with an implemented execution contract are
// accepted; unknown handlers remain inert for forward compatibility.
type tableViewHandlers struct {
	onAccess Value
	getRows  Value
	onTake   Value
	onSkip   Value
	onSelectRows Value
	onSort Value
	onSelectColumns Value
	onDistinct Value
	onGroup Value
	onJoin Value
}

// invokeTableViewFunction invokes a handler without discarding native/closure
// errors or the caller's evaluation context.
func invokeTableViewFunction(handler Value, context *EvaluationContext) (Value, error) {
	return invokeTableViewFunctionWithArgs(handler, nil, context)
}

func invokeTableViewFunctionWithArgs(handler Value, args []Value, context *EvaluationContext) (Value, error) {
	value, _, err := invokeTableViewFunctionWithArgsCompletion(handler, args, context)
	if err != nil {
		return Value{}, err
	}
	return value, nil
}

// invokeTableViewFunctionWithArgsCompletion separates callback completion from
// consumer cancellation. A successful callback result can be committed by the
// iterator before the cancellation is returned to the current consumer.
func invokeTableViewFunctionWithArgsCompletion(handler Value, args []Value, context *EvaluationContext) (value Value, completed bool, err error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			value = Value{}
			completed = false
			if contextErr := context.HostContext().Err(); contextErr != nil {
				err = contextErr
			} else {
				err = fmt.Errorf("Table.View handler panicked: %v", recovered)
			}
		}
	}()
	if handler.Kind() != KindFunction {
		return Value{}, false, fmt.Errorf("Table.View handler must be a function")
	}
	if err := reserveCallbackArgumentBytes(context, int64(len(args)), "Table.View handler"); err != nil {
		return Value{}, false, err
	}
	if native, ok := handler.function.(*NativeFunction); ok {
		value, err = native.invokeForCompletionBoundary(args, context)
	} else if closure, ok := handler.function.(*Closure); ok {
		value, err = closure.invokeWithContextForCompletionBoundary(args, context)
	} else {
		value = handler.function.Call(args)
	}
	// Cancellation wins over callback failures, but a valid completed result
	// must remain distinguishable so lifecycle owners can avoid replaying it.
	if err != nil {
		if contextErr := context.HostContext().Err(); contextErr != nil {
			return Value{}, false, contextErr
		}
		return Value{}, false, err
	}
	if mErr, ok := value.Error(); ok {
		handlerErr := fmt.Errorf("Table.View handler: %s", mErr.Message)
		if contextErr := context.HostContext().Err(); contextErr != nil {
			return Value{}, false, contextErr
		}
		return Value{}, false, handlerErr
	}
	completed = true
	if contextErr := context.HostContext().Err(); contextErr != nil {
		return value, true, contextErr
	}
	return value, true, nil
}

func tableView(args []Value, context *EvaluationContext) (Value, error) {
	if len(args) != 2 {
		return Value{}, fmt.Errorf("%w: Table.View requires a table and handlers record", ErrInvalidArity)
	}
	source, ok := args[0].Table()
	if !ok || source == nil {
		return Value{}, fmt.Errorf("Table.View table: %w", ErrTypeMismatch)
	}
	if args[1].Kind() != KindRecord {
		return Value{}, fmt.Errorf("Table.View handlers: %w", ErrTypeMismatch)
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	handlers := tableViewHandlers{}
	for _, entry := range []struct {
		name string
		dst  *Value
	}{{"OnAccess", &handlers.onAccess}, {"GetRows", &handlers.getRows}, {"OnTake", &handlers.onTake}, {"OnSkip", &handlers.onSkip}, {"OnSelectRows", &handlers.onSelectRows}, {"OnSort", &handlers.onSort}, {"OnSelectColumns", &handlers.onSelectColumns}, {"OnDistinct", &handlers.onDistinct}, {"OnGroup", &handlers.onGroup}, {"OnJoin", &handlers.onJoin}} {
		value, found, err := args[1].FieldWithContext(entry.name, context)
		if err != nil {
			return Value{}, fmt.Errorf("Table.View handler %s: %w", entry.name, err)
		}
		if !found || value.Kind() == KindNull {
			continue
		}
		if value.Kind() != KindFunction {
			return Value{}, fmt.Errorf("Table.View handler %s must be a function", entry.name)
		}
		*entry.dst = value
	}

	if err := context.HostContext().Err(); err != nil { return Value{}, err }
	staging := newRetainedByteReservation(context)
	defer staging.Release()
	if err := reserveTableColumnsSchema(staging, source.columns, "Table.View input schema snapshot"); err != nil { return Value{}, err }
	columns := source.Columns()
	if err := context.HostContext().Err(); err != nil { return Value{}, err }
	if err := reserveLazyProjectionSchema(context, len(columns), "Table.View"); err != nil { return Value{}, err }
	result, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		return &tableViewIterator{source: source, handlers: handlers}, nil
	})
	if err != nil {
		return Value{}, err
	}
	result.viewHandlers = &handlers
	result.planOperation = "View"
	result.planDetails = "handler-backed table view"
	result.planSources = []*Table{source}
	result.columnLineage = cloneColumnLineage(source.columnLineage)
	return TableValue(result), nil
}

func sameTableSchema(left, right []TableColumn) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index].Name != right[index].Name || left[index].TypeName != right[index].TypeName || left[index].Optional != right[index].Optional {
			return false
		}
		if (left[index].Type == nil) != (right[index].Type == nil) {
			return false
		}
		if left[index].Type != nil && !semantic.TypesEqual(*left[index].Type, *right[index].Type) {
			return false
		}
	}
	return true
}


// tableViewIterator delays handler execution until the first row request, where
// the actual consumer EvaluationContext is available. Merely constructing or
// opening a view therefore does not force user M callbacks.
type tableViewIterator struct {
	source *Table
	handlers tableViewHandlers
	rows *Table
	inner TableRowIterator
	onAccessDone bool
	initialized bool
	closed bool
	closeErr error
	terminalErr error
	pendingChildErr error
}

func (it *tableViewIterator) initialize(context *EvaluationContext) error {
	if it.initialized { return nil }
	if !it.onAccessDone && it.handlers.onAccess.Kind() == KindFunction {
		_, completed, err := invokeTableViewFunctionWithArgsCompletion(it.handlers.onAccess, nil, context)
		if completed {
			it.onAccessDone = true
		}
		if err != nil {
			return fmt.Errorf("Table.View OnAccess: %w", err)
		}
	} else {
		it.onAccessDone = true
	}
	if err := context.HostContext().Err(); err != nil {
		return err
	}
	if it.rows == nil {
		rows := it.source
		if it.handlers.getRows.Kind() == KindFunction {
			value, completed, err := invokeTableViewFunctionWithArgsCompletion(it.handlers.getRows, nil, context)
			if completed {
				var ok bool
				rows, ok = value.Table()
				if !ok || rows == nil {
					return fmt.Errorf("Table.View GetRows must return a table: %w", ErrTypeMismatch)
				}
				if !sameTableSchema(it.source.columns, rows.columns) {
					return fmt.Errorf("Table.View GetRows returned a table with a different schema")
				}
				// Publish the resolved source even when the callback completed
				// concurrently with cancellation; a retry must not replay it.
				it.rows = rows
			}
			if err != nil {
					return fmt.Errorf("Table.View GetRows: %w", err)
			}
		} else {
			it.rows = rows
		}
	}
	if err := context.HostContext().Err(); err != nil {
		return err
	}
	inner, err := it.rows.Iterate()
	if err != nil { return err }
	it.inner = inner
	it.initialized = true
	return nil
}

func (it *tableViewIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if it.closed { return Value{}, false, errors.Join(tableIteratorClosedError(it.terminalErr, it.closeErr), it.pendingChildErr) }
	if context == nil { context = NewEvaluationContext() }
	if err := context.HostContext().Err(); err != nil { return Value{}, false, err }
	if err := it.initialize(context); err != nil {
		if isTransientEvaluationError(err) { return Value{}, false, err }
		return Value{}, false, it.fail(err)
	}
	row, ok, err := invokeTableIteratorNext(it.inner, context)
	if err != nil {
		if isTransientEvaluationError(err) { return Value{}, false, err }
		return Value{}, false, it.fail(err)
	}
	if !ok {
		if closeErr := it.Close(); closeErr != nil { return Value{}, false, closeErr }
		return Value{}, false, nil
	}
	return row, true, nil
}

func (it *tableViewIterator) fail(err error) error {
	closeErr := it.Close()
	if closeErr != nil { err = errors.Join(err, fmt.Errorf("iterator close: %w", closeErr)) }
	it.terminalErr = err
	return err
}

func (it *tableViewIterator) tableIteratorCleanupPending() bool {
	return it.inner != nil
}

func (it *tableViewIterator) Close() error {
	it.closed = true
	it.source = nil
	it.rows = nil
	it.handlers = tableViewHandlers{}
	it.pendingChildErr = closeTableIteratorOnceAttempt(&it.inner, &it.closeErr)
	return joinTableIteratorCloseErrors(it.closeErr, it.pendingChildErr)
}

// tableViewApplyOperation gives a view handler the opportunity to replace a
// supported table operation. Per the M Table.View contract, a handler failure
// falls back to the ordinary local operation. A successful handler must return
// a table with the view's declared schema.
func tableViewTryOperationWithArgs(source *Table, handler Value, args []Value, expectedSchema []TableColumn, context *EvaluationContext) (*Table, bool, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	// A canceled consumer must not start connector work or enter a local
	// fallback merely because the operation has a view handler.
	if err := context.HostContext().Err(); err != nil {
		return nil, false, err
	}
	if source == nil || source.viewHandlers == nil || handler.Kind() != KindFunction {
		return nil, false, nil
	}
	value, err := invokeTableViewFunctionWithArgs(handler, args, context)
	if err != nil {
		if isTransientEvaluationError(err) { return nil, false, err }
		return nil, false, nil
	}
	if context != nil {
		if err := context.HostContext().Err(); err != nil { return nil, false, err }
	}
	result, ok := value.Table()
	if !ok || result == nil || !sameTableSchema(expectedSchema, result.columns) {
		return nil, false, nil
	}
	return result, true, nil
}

func tableViewTryOperation(source *Table, handler Value, argument Value, expectedSchema []TableColumn, context *EvaluationContext) (*Table, bool, error) {
	return tableViewTryOperationWithArgs(source, handler, []Value{argument}, expectedSchema, context)
}

func tableViewApplyOperation(source *Table, handler Value, argument Value, context *EvaluationContext, fallback func() (*Table, error)) (*Table, error) {
	result, handled, err := tableViewTryOperation(source, handler, argument, source.columns, context)
	if err != nil { return nil, err }
	if handled { return result, nil }
	return fallback()
}

func tableViewHandlerValue(table *Table, name string) Value {
	if table == nil || table.viewHandlers == nil {
		return Value{}
	}
	switch name {
	case "OnTake":
		return table.viewHandlers.onTake
	case "OnSkip":
		return table.viewHandlers.onSkip
	case "OnSelectRows":
		return table.viewHandlers.onSelectRows
	case "OnSort":
		return table.viewHandlers.onSort
	case "OnSelectColumns":
		return table.viewHandlers.onSelectColumns
	case "OnDistinct":
		return table.viewHandlers.onDistinct
	case "OnGroup":
		return table.viewHandlers.onGroup
	case "OnJoin":
		return table.viewHandlers.onJoin
	default:
		return Value{}
	}
}

 // tableViewApplyJoin offers the view on either side of a join a chance to
 // fold it. JoinSide.Left is 0 and JoinSide.Right is 1. The key list is the
 // key-column list belonging to the view receiving the callback.
func tableViewApplyJoin(left, right *Table, leftKeys, rightKeys []string, kind JoinKind, kindValue Value, context *EvaluationContext, fallback func() (*Table, error)) (*Table, error) {
	attempt := func(source *Table, side int64, keys []string, expectedSchema []TableColumn) (*Table, bool, error) {
		if source == nil || source.viewHandlers == nil {
			return nil, false, nil
		}
		// Reserve the key-list payload before allocating its Value slots.
		// The five-element callback tuple is charged by
		// invokeTableViewFunctionWithArgs below.
		if err := reserveCallbackArgumentBytes(context, int64(len(keys)), "Table.View OnJoin keys"); err != nil {
			return nil, false, err
		}
		keyValues := make([]Value, len(keys))
		for i, key := range keys { keyValues[i] = TextValue(key) }
		joinSide := NumberFromInt64(side)
		result, handled, err := tableViewTryOperationWithArgs(
			source,
			tableViewHandlerValue(source, "OnJoin"),
			[]Value{joinSide, TableValue(left), TableValue(right), ListValue(keyValues...), kindValue},
			expectedSchema,
			context,
		)
		if err != nil { return nil, false, err }
		if !handled { return nil, false, nil }
		return result, true, nil
	}

	if context == nil {
		context = NewEvaluationContext()
	}
	// Do not start local schema/fallback work for a consumer that has already
	// been canceled. The fallback may itself force lazy inputs, so check again
	// before dispatching a handler if that preparation canceled the consumer.
	if err := context.HostContext().Err(); err != nil {
		return nil, err
	}
	// The output schema is determined by the local join implementation. Build
	// it before invoking a handler so handler output can be checked exactly.
	expected, err := fallback()
	if err != nil { return nil, err }
	if err := context.HostContext().Err(); err != nil {
		return nil, err
	}
	if left != nil && left.viewHandlers != nil && left.viewHandlers.onJoin.Kind() == KindFunction {
		handled, ok, handlerErr := attempt(left, 0, leftKeys, expected.columns)
		if handlerErr != nil { return nil, handlerErr }
		if ok && sameTableSchema(expected.columns, handled.columns) { return handled, nil }
	}
	if right != nil && right.viewHandlers != nil && right.viewHandlers.onJoin.Kind() == KindFunction {
		handled, ok, handlerErr := attempt(right, 1, rightKeys, expected.columns)
		if handlerErr != nil { return nil, handlerErr }
		if ok && sameTableSchema(expected.columns, handled.columns) { return handled, nil }
	}
	_ = kind
	return expected, nil
}
