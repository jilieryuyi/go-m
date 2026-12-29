package runtime

import (
	"errors"
	"fmt"
	"sort"
	"unsafe"

	"github.com/jilieryuyi/go-m/semantic"
)

// recordAdvancedFunctions contains record operations whose behavior is shared
// by the M standard library and the table runtime.
func recordAdvancedFunctions() []*NativeFunction {
	functions := []*NativeFunction{
		stdlibFunction("Record.FieldCount", []string{"record"}, nil, recordFieldCount),
		stdlibFunction("Record.FieldValues", []string{"record"}, nil, recordFieldValues),
		stdlibFunction("Record.ToList", []string{"record"}, nil, recordFieldValues),
		stdlibFunction("Record.FromList", []string{"list", "fields"}, nil, recordFromList),
		stdlibFunctionWithOptional("Record.ReorderFields", []string{"record", "fieldOrder", "missingField"}, []int{2}, reorderRecordFields),
		stdlibFunctionWithOptional("Record.TransformFields", []string{"record", "transformOperations", "missingField"}, []int{2}, transformRecordFields),
		stdlibFunction("Record.ToTable", []string{"record"}, nil, recordToTable),
		stdlibFunction("Record.FromTable", []string{"table"}, tableUnary, recordFromTable),
	}
	for index, function := range functions {
		switch function.Name {
		case "Record.FieldCount":
			functions[index] = typedNativeNames(function, []string{"record"}, "number")
		case "Record.FieldValues", "Record.ToList":
			functions[index] = typedNativeNames(function, []string{"record"}, "list")
		case "Record.FromList":
			functions[index] = typedNativeNames(function, []string{"list", "any"}, "record")
		case "Record.ReorderFields", "Record.TransformFields":
			functions[index] = typedNativeNames(function, []string{"record", "list", "any"}, "record")
		case "Record.ToTable":
			functions[index] = typedNativeNames(function, []string{"record"}, "table")
		case "Record.FromTable":
			functions[index] = typedNativeNames(function, []string{"table"}, "record")
		}
	}
	return functions
}

func recordFieldThunks(record Value, context *EvaluationContext) ([]LazyRecordField, error) {
	backing, ok := record.recordBackingValue()
	if !ok {
		return nil, ErrTypeMismatch
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	if err := context.HostContext().Err(); err != nil {
		return nil, err
	}
	if backing.lazyFields != nil {
		if err := reserveRecordThunkStorage(context, int64(len(backing.lazyFields)), 32, "Record field thunk snapshot"); err != nil {
			return nil, err
		}
		fields := make([]LazyRecordField, len(backing.lazyFields))
		copy(fields, backing.lazyFields)
		return fields, nil
	}
	// Eager fields need both a retained LazyRecordField slot and a thunk
	// wrapper. Reserve the complete conservative amount before allocating.
	if err := reserveRecordThunkStorage(context, int64(len(backing.record)), 96, "Record field thunk creation"); err != nil {
		return nil, err
	}
	fields := make([]LazyRecordField, len(backing.record))
	for i, field := range backing.record {
		value := field.Value
		fields[i] = LazyRecordField{Name: field.Name, Thunk: NewThunk(func(*EvaluationContext) (Value, error) { return value, nil })}
	}
	return fields, nil
}

// reserveRecordThunkStorage charges an owned LazyRecordField slice. Eager
// records additionally pay for one thunk wrapper per field. The reservation
// is atomic so a rejected operation never leaves a partially charged prefix.
func reserveRecordThunkStorage(context *EvaluationContext, count, bytesPerField int64, operation string) error {
	const maxInt64 = int64(^uint64(0) >> 1)
	if count < 0 || bytesPerField < 0 || (bytesPerField != 0 && count > maxInt64/bytesPerField) {
		return fmt.Errorf("%s size overflow", operation)
	}
	if err := context.consumeBytes(count * bytesPerField); err != nil {
		return fmt.Errorf("%s: %w", operation, err)
	}
	return nil
}

// reserveRecordOperationStorage atomically reserves several count/size pairs.
// Each pair is (element count, conservative bytes per retained element).
func recordOperationStorageBytes(operation string, pairs ...int64) (int64, error) {
	const maxInt64 = int64(^uint64(0) >> 1)
	var total int64
	for i := 0; i+1 < len(pairs); i += 2 {
		count, size := pairs[i], pairs[i+1]
		if count < 0 || size < 0 || (size != 0 && count > maxInt64/size) {
			return 0, fmt.Errorf("%s size overflow", operation)
		}
		amount := count * size
		if total > maxInt64-amount {
			return 0, fmt.Errorf("%s size overflow", operation)
		}
		total += amount
	}
	if len(pairs)%2 != 0 {
		return 0, fmt.Errorf("%s invalid reservation", operation)
	}
	return total, nil
}

func reserveRecordOperationStorage(context *EvaluationContext, operation string, pairs ...int64) error {
	if context == nil {
		context = NewEvaluationContext()
	}
	total, err := recordOperationStorageBytes(operation, pairs...)
	if err != nil {
		return err
	}
	if err := context.consumeBytes(total); err != nil {
		return fmt.Errorf("%s: %w", operation, err)
	}
	return nil
}

func reorderRecordFields(args []Value, context *EvaluationContext) (Value, error) {
	if len(args) < 2 {
		return Value{}, fmt.Errorf("Record.ReorderFields requires record and field order")
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	fields, err := recordFieldThunks(args[0], context)
	if err != nil {
		return Value{}, err
	}
	names, err := textList(args[1], context)
	if err != nil {
		return Value{}, err
	}
	policy := "Error"
	if len(args) > 2 && args[2].Kind() != KindNull {
		policy, err = missingFieldPolicy(args[2])
		if err != nil {
			return Value{}, err
		}
	}
	// One combined index tracks source positions and duplicate requests.
	// Its capacity includes unknown names so Ignore and UseNull still detect
	// repeated requests without a second set allocation.
	if err := reserveRecordOperationStorage(context, "Record.ReorderFields",
		int64(len(fields))+int64(len(names)), 64,
		int64(len(fields)+len(names)), 32); err != nil {
		return Value{}, err
	}
	type reorderIndexEntry struct {
		position  int
		hasField  bool
		requested bool
	}
	index := make(map[string]reorderIndexEntry, len(fields)+len(names))
	for i, field := range fields {
		if err := context.HostContext().Err(); err != nil {
			return Value{}, err
		}
		index[field.Name] = reorderIndexEntry{position: i, hasField: true}
	}
	// M semantics intentionally separate destination slots from requested
	// field order: sort only the positions, then place fields in request order.
	// Pairing and sorting these values together changes Record.ReorderFields
	// (for example, requesting c,a must produce [c,b,a]).
	positions := make([]int, 0, len(names))
	ordered := make([]LazyRecordField, 0, len(names))
	for _, name := range names {
		if err := context.HostContext().Err(); err != nil {
			return Value{}, err
		}
		entry := index[name]
		if entry.requested {
			return Value{}, fmt.Errorf("Record.ReorderFields: duplicate field %q", name)
		}
		entry.requested = true
		index[name] = entry
		if !entry.hasField {
			switch policy {
			case "Ignore":
				continue
			case "UseNull":
				positions = append(positions, len(fields)+len(ordered))
				ordered = append(ordered, LazyRecordField{Name: name, Thunk: NewThunk(func(*EvaluationContext) (Value, error) { return NullValue(), nil })})
				continue
			default:
				return Value{}, fmt.Errorf("Record.ReorderFields: field %q not found", name)
			}
		}
		positions = append(positions, entry.position)
		ordered = append(ordered, fields[entry.position])
	}
	sort.Ints(positions)
	if err := context.HostContext().Err(); err != nil {
		return Value{}, err
	}
	out := make([]LazyRecordField, len(fields), len(fields)+len(ordered))
	copy(out, fields)
	for i, position := range positions {
		if err := context.HostContext().Err(); err != nil {
			return Value{}, err
		}
		if position < len(out) {
			out[position] = ordered[i]
		} else {
			out = append(out, ordered[i])
		}
	}
	return lazyRecordValue(out), nil
}
func missingFieldPolicy(value Value) (string, error) {
	if number, ok := value.Number(); ok && number.IsInt() && number.Num().IsInt64() {
		switch number.Num().Int64() {
		case 0:
			return "Error", nil
		case 1:
			return "Ignore", nil
		case 2:
			return "UseNull", nil
		}
	}
	name, ok := value.Text()
	if !ok {
		return "", fmt.Errorf("%w: missingField must be a MissingField constant", ErrTypeMismatch)
	}
	switch name {
	case "Error", "MissingField.Error":
		return "Error", nil
	case "Ignore", "MissingField.Ignore":
		return "Ignore", nil
	case "UseNull", "MissingField.UseNull":
		return "UseNull", nil
	default:
		return "", fmt.Errorf("unknown missing-field policy %q", name)
	}
}

type recordTransformOperation struct {
	fieldName string
	transform Value
}

func transformRecordFields(args []Value, context *EvaluationContext) (Value, error) {
	if len(args) < 2 {
		return Value{}, fmt.Errorf("Record.TransformFields requires record and transform operations")
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	fields, err := recordFieldThunks(args[0], context)
	if err != nil {
		return Value{}, err
	}
	if args[1].Kind() != KindList {
		return Value{}, fmt.Errorf("Record.TransformFields operations must be a list")
	}
	operationCount64, known := args[1].ListLength()
	if !known {
		operationCount64, err = args[1].ListLengthWithContext(context)
		if err != nil {
			return Value{}, fmt.Errorf("Record.TransformFields operations: %w", err)
		}
	}
	if operationCount64 > int64(int(^uint(0)>>1)) {
		return Value{}, fmt.Errorf("Record.TransformFields operation list is too large")
	}
	operationCount := int(operationCount64)
	// Inspect the two-element shorthand without materializing a temporary
	// []Value. The same indexed path is used for each explicit operation pair.
	shorthand := false
	if operationCount == 2 {
		first, itemErr := args[1].ListItem(context, 0)
		if itemErr != nil {
			return Value{}, fmt.Errorf("Record.TransformFields operation 0: %w", itemErr)
		}
		second, itemErr := args[1].ListItem(context, 1)
		if itemErr != nil {
			return Value{}, fmt.Errorf("Record.TransformFields operation 1: %w", itemErr)
		}
		shorthand = first.Kind() == KindText && second.Kind() == KindFunction
	}
	if shorthand {
		operationCount = 1
	}
	// A single combined name index tracks both source-field positions and
	// requested operation positions. The ordered slice retains request order
	// for MissingField.UseNull without a second lookup map.
	if err := reserveRecordOperationStorage(context, "Record.TransformFields",
		int64(len(fields)+operationCount), 48,
		int64(operationCount), 48,
		int64(len(fields)+operationCount), 96); err != nil {
		return Value{}, err
	}
	type transformIndexEntry struct {
		operationIndex int
		hasField       bool
		hasOperation   bool
	}
	nameIndex := make(map[string]transformIndexEntry, len(fields)+operationCount)
	for _, field := range fields {
		if err := context.HostContext().Err(); err != nil {
			return Value{}, err
		}
		entry := nameIndex[field.Name]
		entry.hasField = true
		nameIndex[field.Name] = entry
	}
	orderedOperations := make([]recordTransformOperation, 0, operationCount)
	for i := 0; i < operationCount; i++ {
		if err := context.HostContext().Err(); err != nil {
			return Value{}, err
		}
		var nameValue, transformValue Value
		if shorthand {
			nameValue, err = args[1].ListItem(context, 0)
			if err == nil {
				transformValue, err = args[1].ListItem(context, 1)
			}
			if err != nil {
				return Value{}, fmt.Errorf("Record.TransformFields shorthand: %w", err)
			}
		} else {
			operation, itemErr := args[1].ListItem(context, int64(i))
			if itemErr != nil {
				return Value{}, fmt.Errorf("Record.TransformFields operation %d: %w", i, itemErr)
			}
			if operation.Kind() != KindList {
				return Value{}, fmt.Errorf("Record.TransformFields operation %d must contain {fieldName, transformation}", i)
			}
			pairLength, pairKnown := operation.ListLength()
			if !pairKnown {
				pairLength, itemErr = operation.ListLengthWithContext(context)
				if itemErr != nil {
					return Value{}, fmt.Errorf("Record.TransformFields operation %d: %w", i, itemErr)
				}
			}
			if pairLength != 2 {
				return Value{}, fmt.Errorf("Record.TransformFields operation %d must contain {fieldName, transformation}", i)
			}
			nameValue, itemErr = operation.ListItem(context, 0)
			if itemErr == nil {
				transformValue, itemErr = operation.ListItem(context, 1)
			}
			if itemErr != nil {
				return Value{}, fmt.Errorf("Record.TransformFields operation %d: %w", i, itemErr)
			}
		}
		name, ok := nameValue.Text()
		if !ok {
			return Value{}, fmt.Errorf("Record.TransformFields operation %d field name must be text", i)
		}
		entry := nameIndex[name]
		if entry.hasOperation {
			return Value{}, fmt.Errorf("Record.TransformFields: field %q has multiple operations", name)
		}
		if transformValue.Kind() != KindFunction {
			return Value{}, fmt.Errorf("Record.TransformFields operation %d transformation must be a function", i)
		}
		entry.operationIndex = len(orderedOperations)
		entry.hasOperation = true
		nameIndex[name] = entry
		orderedOperations = append(orderedOperations, recordTransformOperation{fieldName: name, transform: transformValue})
	}
	policy := "Error"
	if len(args) > 2 && args[2].Kind() != KindNull {
		policy, err = missingFieldPolicy(args[2])
		if err != nil {
			return Value{}, err
		}
	}
	for _, operation := range orderedOperations {
		if err := context.HostContext().Err(); err != nil {
			return Value{}, err
		}
		if !nameIndex[operation.fieldName].hasField && policy == "Error" {
			return Value{}, fmt.Errorf("Record.TransformFields: field %q not found", operation.fieldName)
		}
	}
	out := make([]LazyRecordField, 0, len(fields)+len(orderedOperations))
	for _, field := range fields {
		if err := context.HostContext().Err(); err != nil {
			return Value{}, err
		}
		entry := nameIndex[field.Name]
		if !entry.hasOperation {
			out = append(out, field)
			continue
		}
		sourceThunk := field.Thunk
		fieldName := field.Name
		transformFn := orderedOperations[entry.operationIndex].transform
		out = append(out, LazyRecordField{Name: fieldName, Thunk: newDepthTransparentThunk(func(ctx *EvaluationContext) (Value, error) {
			value, forceErr := sourceThunk.Force(ctx)
			if forceErr != nil {
				return Value{}, forceErr
			}
			result, callErr := invokeMFunctionWithBudgetedArg(transformFn, value, ctx, "Record.TransformFields transformation")
			if callErr != nil {
				return Value{}, fmt.Errorf("Record.TransformFields field %q: %w", fieldName, callErr)
			}
			return result, nil
		})})
	}
	if policy == "UseNull" {
		for _, operation := range orderedOperations {
			if err := context.HostContext().Err(); err != nil {
				return Value{}, err
			}
			if nameIndex[operation.fieldName].hasField {
				continue
			}
			transformFn := operation.transform
			fieldName := operation.fieldName
			out = append(out, LazyRecordField{Name: fieldName, Thunk: newDepthTransparentThunk(func(ctx *EvaluationContext) (Value, error) {
				result, callErr := invokeMFunctionWithBudgetedArg(transformFn, NullValue(), ctx, "Record.TransformFields transformation")
				if callErr != nil {
					return Value{}, fmt.Errorf("Record.TransformFields field %q: %w", fieldName, callErr)
				}
				return result, nil
			})})
		}
	}
	return lazyRecordValue(out), nil
}
func invokeMFunction(function Value, arguments []Value, context *EvaluationContext) (Value, error) {
	callable, ok := function.Function()
	if !ok {
		return Value{}, ErrTypeMismatch
	}
	if closure, ok := callable.(*Closure); ok {
		// Stateful lazy operators defer cancellation until a successfully
		// completed callback result has been committed. Use the matching
		// closure boundary so cancellation raised by a nested native call does
		// not abort the enclosing M callback after user code has already run.
		var result Value
		var callErr error
		if context != nil && context.postCancellationDeferred() {
			result, callErr = closure.invokeWithContextForCompletionBoundary(arguments, context)
		} else {
			result, callErr = closure.InvokeWithContext(arguments, context)
		}
		if callErr != nil {
			return Value{}, callErr
		}
		return validateMFunctionResult(result)
	}
	if native, ok := callable.(*NativeFunction); ok {
		return native.Invoke(arguments, context)
	}
	result, callErr := invokeLegacyCallableWithContext(callable, arguments, context)
	if callErr != nil {
		return Value{}, callErr
	}
	return validateMFunctionResult(result)
}

// validateMFunctionResult gives Closure and legacy callback results the same
// error-value and invalid-value contract. NativeFunction performs this check
// as part of validateNativeResult, including its declared return-type check.
func validateMFunctionResult(result Value) (Value, error) {
	if result.Kind() == KindError {
		return Value{}, mErrorFromValue(result)
	}
	if !result.IsValid() {
		return Value{}, fmt.Errorf("function returned an invalid value")
	}
	return result, nil
}

type recordTableIterator struct {
	record Value
	index  int
	closed bool
}

// tableRowsAlreadyNormalized marks Record.ToTable's rows as complete records.
// Next constructs both declared columns and charges their retained storage
// before publishing the row, so a second schema-normalization pass would add
// an unrelated schema-index reservation after the row has already been built.
func (*recordTableIterator) tableRowsAlreadyNormalized() {}

func (it *recordTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if it.closed {
		return Value{}, false, nil
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	if err := context.HostContext().Err(); err != nil {
		return Value{}, false, err
	}
	backing, ok := it.record.recordBackingValue()
	if !ok {
		return Value{}, false, ErrTypeMismatch
	}
	count := len(backing.record)
	if backing.lazyFields != nil {
		count = len(backing.lazyFields)
	}
	if it.index >= count {
		// EOF is terminal for this iterator. Drop the source record so a
		// completed traversal does not retain its nested value graph until
		// the caller eventually invokes Close.
		it.closed = true
		it.record = Value{}
		return Value{}, false, nil
	}
	var name string
	if backing.lazyFields != nil {
		name = backing.lazyFields[it.index].Name
	} else {
		name = backing.record[it.index].Name
	}
	// A ToTable row retains two RecordField slots and a two-entry name
	// index. Reserve the complete row before forcing the source field: a
	// budget rejection must not execute a lazy field that cannot be retained.
	if err := reserveRecordOperationStorage(context, "Record.ToTable row", 1, 352); err != nil {
		return Value{}, false, err
	}
	value, found, err := it.record.FieldWithContext(name, context)
	if err != nil {
		return Value{}, false, fmt.Errorf("Record.ToTable field %q: %w", name, err)
	}
	if !found {
		return Value{}, false, fmt.Errorf("Record.ToTable field %q disappeared", name)
	}
	fields := make([]RecordField, 2)
	fields[0] = RecordField{Name: "Name", Value: TextValue(name)}
	fields[1] = RecordField{Name: "Value", Value: value}
	row, err := recordValueOwned(fields)
	if err != nil {
		return Value{}, false, err
	}
	it.index++
	return row, true, nil
}

func (it *recordTableIterator) Close() error {
	it.closed = true
	it.record = Value{}
	return nil
}

// tableIteratorCleanupPending reports whether this iterator still retains the
// source record. EOF and Close both clear that ownership synchronously.
func (it *recordTableIterator) tableIteratorCleanupPending() bool {
	return it != nil && !it.closed
}

func recordToTable(args []Value, _ *EvaluationContext) (Value, error) {
	record := args[0]
	if !record.IsRecordLike() {
		return Value{}, ErrTypeMismatch
	}
	table, err := NewLazyTable(
		[]TableColumn{{Name: "Name", TypeName: "text"}, {Name: "Value", TypeName: "any"}},
		func() (TableRowIterator, error) { return &recordTableIterator{record: record}, nil },
	)
	if err != nil {
		return Value{}, err
	}
	return TableValue(table), nil
}

func recordFromTable(args []Value, context *EvaluationContext) (result Value, resultErr error) {
	table, ok := args[0].Table()
	if !ok {
		return Value{}, ErrTypeMismatch
	}
	if table == nil {
		return Value{}, fmt.Errorf("Record.FromTable: nil table")
	}
	if tableColumnIndex(table.columns, "Name") < 0 || tableColumnIndex(table.columns, "Value") < 0 {
		return Value{}, fmt.Errorf("Record.FromTable requires Name and Value columns")
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	materialized := table.iteratorFactory == nil &&
		table.distinctSource == nil && table.filterSource == nil &&
		table.projectionSource == nil && table.renameSource == nil && table.windowSource == nil
	var conversionTable *Table
	var err error
	if materialized {
		// A materialized Table has already validated and normalized every row
		// at construction. Reuse its slice iterator instead of wrapping it in a
		// lazy table, which would allocate a second schema index and normalize
		// every row again during Record.FromTable.
		conversionTable = table
	} else {
		// Lazy sources must expose raw field presence before the validating
		// iterator can synthesize nulls for absent optional columns.
		conversionTable, err = NewLazyTable(cloneTableColumns(table.columns), func() (TableRowIterator, error) {
			var source TableRowIterator
			if table.iteratorFactory == nil {
				source = &sliceTableIterator{rows: table.rows}
			} else {
				var openErr error
				source, openErr = invokeTableIteratorFactory(table.iteratorFactory)
				if openErr != nil {
					if source != nil {
						openErr = joinTableIteratorCloseErrors(openErr, invokeTableIteratorClose(source))
					}
					return nil, openErr
				}
				if source == nil {
					return nil, fmt.Errorf("Record.FromTable source iterator factory returned nil")
				}
			}
			return &recordFromTableRequiredFieldsIterator{inner: source}, nil
		})
		if err != nil {
			return Value{}, fmt.Errorf("Record.FromTable table: %w", err)
		}
	}
	iterator, err := conversionTable.Iterate()
	if err != nil {
		return Value{}, fmt.Errorf("Record.FromTable iterator: %w", err)
	}
	reservedBytes := int64(0)
	published := false
	defer func() {
		if closeErr := iterator.Close(); closeErr != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("Record.FromTable iterator close: %w", closeErr))
		}
		// Close failure also prevents the result from being returned. Decide
		// whether to retain the reservation only after cleanup has completed.
		if !published || resultErr != nil {
			context.releaseBytes(reservedBytes)
		}
	}()
	fields := make([]RecordField, 0)
	seen := make(map[string]struct{})
	if materialized && len(table.rows) > 0 {
		// The output field count is exact for a plain materialized table.
		const recordFieldStorageBytes int64 = 112
		rowCount := int64(len(table.rows))
		if rowCount > int64(^uint64(0)>>1)/recordFieldStorageBytes {
			return Value{}, fmt.Errorf("Record.FromTable field capacity size overflow")
		}
		reservation := rowCount * recordFieldStorageBytes
		if err := context.consumeBytes(reservation); err != nil {
			return Value{}, fmt.Errorf("Record.FromTable field capacity: %w", err)
		}
		reservedBytes += reservation
		fields = make([]RecordField, 0, len(table.rows))
		seen = make(map[string]struct{}, len(table.rows))
	}
	for rowIndex := 0; ; rowIndex++ {
		if err := context.HostContext().Err(); err != nil {
			return Value{}, err
		}
		row, more, nextErr := invokeTableIteratorNextOwned(iterator, context)
		if nextErr != nil {
			return Value{}, fmt.Errorf("Record.FromTable row %d: %w", rowIndex, nextErr)
		}
		if !more {
			break
		}
		field, rowErr := func() (field RecordField, rowErr error) {
			// FromTable consumes each normalized row into its own output. The
			// iterator's published-row reservation is therefore temporary input
			// storage and must be released on every success and failure path.
			defer func() {
				if releaseErr := releaseOwnedTableIteratorRow(iterator); releaseErr != nil {
					rowErr = errors.Join(rowErr, fmt.Errorf("Record.FromTable row %d release: %w", rowIndex, releaseErr))
				}
			}()
			nameValue, found, fieldErr := row.FieldWithContext("Name", context)
			if fieldErr != nil {
				return RecordField{}, fmt.Errorf("Record.FromTable row %d Name: %w", rowIndex, fieldErr)
			}
			if !found {
				return RecordField{}, fmt.Errorf("Record.FromTable row %d is missing Name", rowIndex)
			}
			name, ok := nameValue.Text()
			if !ok {
				return RecordField{}, fmt.Errorf("Record.FromTable row %d Name must be text", rowIndex)
			}
			if _, duplicate := seen[name]; duplicate {
				return RecordField{}, fmt.Errorf("Record.FromTable duplicate field name %q", name)
			}
			// Reserve retained field/name storage before forcing Value. Keep a
			// transaction total so any later failure releases all unpublished
			// output storage, including earlier rows.
			var reservation int64
			if materialized {
				reservation = int64(len(name))
			} else {
				reservation, err = recordOperationStorageBytes("Record.FromTable field", 1, 112, 1, int64(len(name)))
				if err != nil {
					return RecordField{}, err
				}
			}
			if err := context.consumeBytes(reservation); err != nil {
				return RecordField{}, fmt.Errorf("Record.FromTable row %d field %q allocation: %w", rowIndex, name, err)
			}
			reservedBytes += reservation
			value, found, fieldErr := row.FieldWithContext("Value", context)
			if fieldErr != nil {
				return RecordField{}, fmt.Errorf("Record.FromTable row %d Value: %w", rowIndex, fieldErr)
			}
			if !found {
				return RecordField{}, fmt.Errorf("Record.FromTable row %d is missing Value", rowIndex)
			}
			seen[name] = struct{}{}
			return RecordField{Name: name, Value: value}, nil
		}()
		if rowErr != nil {
			return Value{}, rowErr
		}
		fields = append(fields, field)
	}
	result, resultErr = recordValueOwned(fields)
	if resultErr == nil {
		published = true
	}
	return result, resultErr
}

// recordFromTableRequiredFieldsIterator checks field presence on the raw
// source row, before validatingTableIterator can synthesize nulls for optional
// schema columns. It deliberately inspects names only and never forces a lazy
// Value thunk.
type recordFromTableRequiredFieldsIterator struct {
	inner   TableRowIterator
	closeErr error
}

func (it *recordFromTableRequiredFieldsIterator) Next(context *EvaluationContext) (Value, bool, error) {
	row, ok, err := invokeTableIteratorNext(it.inner, context)
	if err != nil || !ok {
		return row, ok, err
	}
	backing, valid := row.recordBackingValue()
	if !valid {
		return row, true, nil
	}
	foundName, foundValue := false, false
	if backing.lazyFields != nil {
		for _, field := range backing.lazyFields {
			switch field.Name {
			case "Name":
				foundName = true
			case "Value":
				foundValue = true
			}
		}
	} else {
		for _, field := range backing.record {
			switch field.Name {
			case "Name":
				foundName = true
			case "Value":
				foundValue = true
			}
		}
	}
	if !foundName {
		return Value{}, false, fmt.Errorf("Record.FromTable source row is missing Name")
	}
	if !foundValue {
		return Value{}, false, fmt.Errorf("Record.FromTable source row is missing Value")
	}
	return row, true, nil
}

func (it *recordFromTableRequiredFieldsIterator) Close() error {
	if it == nil {
		return nil
	}
	return closeTableIteratorOnceAttempt(&it.inner, &it.closeErr)
}

func (it *recordFromTableRequiredFieldsIterator) tableIteratorCleanupPending() bool {
	if it == nil || it.inner == nil {
		return false
	}
	pending, _ := tableIteratorCleanupPendingSafely(it.inner)
	return pending
}

// reserveRecordFieldStorage accounts for the retained field slot, map/index
// overhead, and field-name bytes as one atomic reservation.
func reserveRecordFieldStorage(context *EvaluationContext, name, operation string) error {
	if context == nil {
		context = NewEvaluationContext()
	}
	const slotAndIndexBytes int64 = 112
	nameBytes := int64(len(name))
	if nameBytes > int64(^uint64(0)>>1)-slotAndIndexBytes {
		return fmt.Errorf("%s field allocation size overflow", operation)
	}
	if err := context.consumeBytes(slotAndIndexBytes + nameBytes); err != nil {
		return fmt.Errorf("%s field allocation: %w", operation, err)
	}
	return nil
}

func recordFieldOrDefault(args []Value, context *EvaluationContext) (Value, error) {
	if len(args) < 2 {
		return Value{}, fmt.Errorf("Record.FieldOrDefault requires record and field")
	}
	defaultValue := NullValue()
	if len(args) > 2 {
		defaultValue = args[2]
	}
	name, ok := args[1].Text()
	if !ok {
		return Value{}, fmt.Errorf("Record.FieldOrDefault field: %w", ErrTypeMismatch)
	}
	record := args[0]
	if record.Kind() == KindNull {
		return defaultValue, nil
	}
	if !record.IsRecordLike() {
		return Value{}, fmt.Errorf("Record.FieldOrDefault record: %w", ErrTypeMismatch)
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	value, found, err := record.FieldWithContext(name, context)
	if err != nil {
		return Value{}, fmt.Errorf("Record.FieldOrDefault field %q: %w", name, err)
	}
	if !found {
		return defaultValue, nil
	}
	return value, nil
}

func recordFieldCount(args []Value, _ *EvaluationContext) (Value, error) {
	if len(args) < 1 {
		return Value{}, fmt.Errorf("Record.FieldCount requires record")
	}
	record := args[0]
	backing, ok := record.recordBackingValue()
	if !ok {
		return Value{}, ErrTypeMismatch
	}
	count := len(backing.record)
	if backing.lazyFields != nil {
		count = len(backing.lazyFields)
	}
	return NumberFromInt64(int64(count)), nil
}

func recordFieldNames(args []Value, context *EvaluationContext) ([]Value, error) {
	if len(args) < 1 {
		return nil, fmt.Errorf("Record.FieldNames requires record")
	}
	backing, ok := args[0].recordBackingValue()
	if !ok {
		return nil, ErrTypeMismatch
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	if err := context.HostContext().Err(); err != nil {
		return nil, err
	}

	count := len(backing.record)
	if backing.lazyFields != nil {
		count = len(backing.lazyFields)
	}
	// FieldNames creates one retained Value slot per field. Reserve the
	// complete result before allocating so a rejected operation has no
	// partially charged prefix or partially built output.
	if err := reserveRecordOperationStorage(context, "Record.FieldNames", int64(count), int64(unsafe.Sizeof(Value{}))); err != nil {
		return nil, err
	}
	names := make([]Value, count)
	for i := 0; i < count; i++ {
		if backing.lazyFields != nil {
			names[i] = TextValue(backing.lazyFields[i].Name)
		} else {
			names[i] = TextValue(backing.record[i].Name)
		}
	}
	return names, nil
}

// recordHasFields checks field existence without allocating replacement
// thunks or forcing any field value. M accepts one name or a list of names.
func recordHasFieldsValue(args []Value, context *EvaluationContext) (Value, error) {
	if len(args) < 2 {
		return Value{}, fmt.Errorf("Record.HasFields requires record and field names")
	}
	backing, ok := args[0].recordBackingValue()
	if !ok {
		return Value{}, ErrTypeMismatch
	}
	if context == nil {
		context = NewEvaluationContext()
	}

	fieldCount := len(backing.record)
	if backing.lazyFields != nil {
		fieldCount = len(backing.lazyFields)
	}
	nameCount := int64(1)
	if args[1].Kind() == KindList {
		length, err := args[1].ListLengthWithContext(context)
		if err != nil {
			return Value{}, fmt.Errorf("Record.HasFields fieldNames: %w", err)
		}
		nameCount = length
	} else if _, ok := args[1].Text(); !ok {
		return Value{}, fmt.Errorf("Record.HasFields fieldNames must be text or a list of text")
	}
	// Reserve both the textList copy and membership index before either
	// allocation. A scalar field name still uses a one-slot name slice.
	if err := reserveRecordOperationStorage(context, "Record.HasFields",
		int64(fieldCount), 64,
		nameCount, 16); err != nil {
		return Value{}, err
	}
	var names []string
	if name, ok := args[1].Text(); ok {
		names = []string{name}
	} else {
		var err error
		names, err = textList(args[1], context)
		if err != nil {
			return Value{}, fmt.Errorf("Record.HasFields fieldNames: %w", err)
		}
	}
	available := make(map[string]struct{}, fieldCount)
	if backing.lazyFields != nil {
		for _, field := range backing.lazyFields {
			available[field.Name] = struct{}{}
		}
	} else {
		for _, field := range backing.record {
			available[field.Name] = struct{}{}
		}
	}
	for _, name := range names {
		if _, found := available[name]; !found {
			return LogicalValue(false), nil
		}
	}
	return LogicalValue(true), nil
}

func recordFieldValues(args []Value, context *EvaluationContext) (Value, error) {
	if len(args) < 1 {
		return Value{}, fmt.Errorf("Record.FieldValues requires record")
	}
	fields, err := recordFieldThunks(args[0], context)
	if err != nil {
		return Value{}, err
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	if err := reserveRecordThunkStorage(context, int64(len(fields)), 8, "Record.FieldValues output"); err != nil {
		return Value{}, err
	}
	values := make([]*Thunk, len(fields))
	for i, field := range fields {
		values[i] = field.Thunk
	}
	return Value{kind: KindList, lazyList: values}, nil
}

func recordFromList(args []Value, context *EvaluationContext) (Value, error) {
	if len(args) < 2 {
		return Value{}, fmt.Errorf("Record.FromList requires list and fields")
	}
	list := args[0]
	if list.Kind() != KindList {
		return Value{}, fmt.Errorf("Record.FromList list: %w", ErrTypeMismatch)
	}
	if context == nil {
		context = NewEvaluationContext()
	}

	var nameCount int64
	switch args[1].Kind() {
	case KindList:
		count, err := args[1].ListLengthWithContext(context)
		if err != nil {
			return Value{}, fmt.Errorf("Record.FromList fields: %w", err)
		}
		nameCount = count
	case KindType:
		typeInfo, ok := args[1].TypeInfo()
		if !ok || typeInfo.Kind != semantic.TypeRecord {
			return Value{}, fmt.Errorf("Record.FromList fields must be a list of text or a record type")
		}
		nameCount = int64(len(typeInfo.Fields))
	default:
		return Value{}, fmt.Errorf("Record.FromList fields must be a list of text or a record type")
	}

	length, err := list.ListLengthWithContext(context)
	if err != nil {
		return Value{}, fmt.Errorf("Record.FromList list length: %w", err)
	}
	if length != nameCount {
		return Value{}, fmt.Errorf("Record.FromList: value count %d does not match field count %d", length, nameCount)
	}
	// Reserve the temporary name copy, duplicate-name index, and retained
	// field/thunk wrappers in one operation before materializing any of them.
	if err := reserveRecordOperationStorage(context, "Record.FromList",
		nameCount, 144); err != nil {
		return Value{}, err
	}

	var names []string
	if args[1].Kind() == KindList {
		names, err = textList(args[1], context)
		if err != nil {
			return Value{}, fmt.Errorf("Record.FromList fields: %w", err)
		}
	} else {
		typeInfo, _ := args[1].TypeInfo()
		names = make([]string, len(typeInfo.Fields))
		for i, field := range typeInfo.Fields {
			names[i] = field.Name
		}
	}
	seen := make(map[string]struct{}, len(names))
	fields := make([]LazyRecordField, len(names))
	for i, name := range names {
		if _, duplicate := seen[name]; duplicate {
			return Value{}, fmt.Errorf("Record.FromList duplicate field name %q", name)
		}
		seen[name] = struct{}{}
		index := int64(i)
		source := list
		fields[i] = LazyRecordField{Name: name, Thunk: NewThunk(func(ctx *EvaluationContext) (Value, error) {
			return source.ListItem(ctx, index)
		})}
	}
	return lazyRecordValue(fields), nil
}

// recordCombine combines records in order. When a field occurs more than once,
// the last record supplies its value while the field retains its first-seen
// position. Values remain lazy; superseded field thunks are never forced.
func recordCombine(args []Value, context *EvaluationContext) (Value, error) {
	if len(args) == 0 || args[0].Kind() != KindList {
		return Value{}, fmt.Errorf("Record.Combine records: %w", ErrTypeMismatch)
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	records, err := args[0].ListWithContext(context)
	if err != nil {
		return Value{}, fmt.Errorf("Record.Combine records: %w", err)
	}
	return combineRecordValues(records, context)
}

// mergeRecordValues applies right-biased record merge semantics. Unlike
// Record.Combine, metadata merging permits a later record to replace an
// earlier field with the same name. Field thunks are retained without forcing
// their values, and the first occurrence determines field order.
func mergeRecordValues(records []Value, context *EvaluationContext) (Value, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	totalFields := int64(0)
	for index, record := range records {
		backing, ok := record.recordBackingValue()
		if !ok {
			return Value{}, fmt.Errorf("metadata merge item %d: %w", index, ErrTypeMismatch)
		}
		count := len(backing.record)
		if backing.lazyFields != nil {
			count = len(backing.lazyFields)
		}
		if int64(count) > int64(^uint64(0)>>1)-totalFields {
			return Value{}, fmt.Errorf("metadata merge field count overflow")
		}
		totalFields += int64(count)
	}
	if err := reserveRecordOperationStorage(context, "metadata merge output", totalFields, 72); err != nil {
		return Value{}, err
	}

	fields := make([]LazyRecordField, 0, totalFields)
	positions := make(map[string]int, totalFields)
	for recordIndex, record := range records {
		recordFields, err := recordFieldThunks(record, context)
		if err != nil {
			return Value{}, fmt.Errorf("metadata merge item %d: %w", recordIndex, err)
		}
		for _, field := range recordFields {
			if position, exists := positions[field.Name]; exists {
				fields[position] = field
				continue
			}
			positions[field.Name] = len(fields)
			fields = append(fields, field)
		}
	}
	return lazyRecordValue(fields), nil
}

// combineRecordValues merges records from left to right. A later field
// replaces the earlier value while retaining the field's first-seen position.
// Field values remain lazy, and callers can share this implementation with the
// '&' operator without materializing an intermediate list.
func combineRecordValues(records []Value, context *EvaluationContext) (Value, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	totalFields := int64(0)
	for index, record := range records {
		backing, ok := record.recordBackingValue()
		if !ok {
			return Value{}, fmt.Errorf("Record.Combine item %d: %w", index, ErrTypeMismatch)
		}
		count := len(backing.record)
		if backing.lazyFields != nil {
			count = len(backing.lazyFields)
		}
		if int64(count) > int64(^uint64(0)>>1)-totalFields {
			return Value{}, fmt.Errorf("Record.Combine field count overflow")
		}
		totalFields += int64(count)
	}
	if err := reserveRecordOperationStorage(context, "Record.Combine output", totalFields, 72); err != nil {
		return Value{}, err
	}

	fields := make([]LazyRecordField, 0, totalFields)
	positions := make(map[string]int, totalFields)
	for recordIndex, record := range records {
		recordFields, fieldErr := recordFieldThunks(record, context)
		if fieldErr != nil {
			return Value{}, fmt.Errorf("Record.Combine item %d: %w", recordIndex, fieldErr)
		}
		for _, field := range recordFields {
			if position, exists := positions[field.Name]; exists {
				fields[position] = field
				continue
			}
			positions[field.Name] = len(fields)
			fields = append(fields, field)
		}
	}
	return lazyRecordValue(fields), nil
}
