package runtime

import (
	"errors"
	"fmt"
	"strings"

	"github.com/jilieryuyi/go-m/semantic"
)

func valueTypeStandardLibraryFunctions() []*NativeFunction {
	return []*NativeFunction{
		stdlibFunctionWithOptional("Value.FromText", []string{"text", "culture"}, []int{1}, func(args []Value, context *EvaluationContext) (Value, error) { return valueFromText(args, context) }),
		stdlibFunction("Value.Compare", []string{"value1", "value2"}, nil, func(args []Value, _ *EvaluationContext) (Value, error) {
			comparison, err := compareSortableValues(args[0], args[1])
			if err != nil {
				return Value{}, fmt.Errorf("Value.Compare: %w", err)
			}
			return NumberFromInt64(int64(comparison)), nil
		}),
		stdlibFunction("Value.Is", []string{"value", "type"}, nil, func(args []Value, context *EvaluationContext) (Value, error) {
			typeInfo, ok := args[1].TypeInfo()
			if !ok {
				return Value{}, fmt.Errorf("Value.Is: second argument must be a type value")
			}
			matches, err := valueMatchesType(args[0], typeInfo, context)
			if err != nil {
				return Value{}, err
			}
			return LogicalValue(matches), nil
		}),
		stdlibFunction("Value.As", []string{"value", "type"}, nil, func(args []Value, context *EvaluationContext) (Value, error) {
			typeInfo, ok := args[1].TypeInfo()
			if !ok {
				return Value{}, fmt.Errorf("Value.As: second argument must be a type value")
			}
			matches, err := valueMatchesType(args[0], typeInfo, context)
			if err != nil {
				return Value{}, err
			}
			if !matches {
				return Value{}, fmt.Errorf("Value.As: value does not conform to %s", typeInfo.String())
			}
			return args[0], nil
		}),

		stdlibFunction("Value.Metadata", []string{"value"}, nil, func(args []Value, _ *EvaluationContext) (Value, error) {
			metadata, found := args[0].Metadata()
			if found {
				return metadata, nil
			}
			return RecordValue()
		}),
		stdlibFunction("Value.RemoveMetadata", []string{"value"}, nil, func(args []Value, _ *EvaluationContext) (Value, error) {
			return args[0].WithoutMetadata(), nil
		}),
		stdlibFunction("Value.ReplaceMetadata", []string{"value", "metadata"}, nil, func(args []Value, _ *EvaluationContext) (Value, error) {
			return args[0].WithMetadata(args[1])
		}),
		stdlibFunction("Value.ReplaceType", []string{"value", "type"}, nil, func(args []Value, context *EvaluationContext) (Value, error) {
			typeInfo, ok := args[1].TypeInfo()
			if !ok {
				return Value{}, fmt.Errorf("Value.ReplaceType: second argument must be a type value")
			}
			matches, err := valueMatchesType(args[0], typeInfo, context)
			if err != nil {
				return Value{}, err
			}
			if !matches {
				return Value{}, fmt.Errorf("Value.ReplaceType: value does not conform to %s", typeInfo.String())
			}
			return args[0].WithDeclaredType(typeInfo), nil
		}),
	}
}

var ErrValueTypeCheckDepthLimit = errors.New("M value type-check depth limit exceeded")

const maxValueTypeCheckDepth = 512

func valueMatchesType(value Value, expected semantic.Type, context *EvaluationContext) (bool, error) {
	return valueMatchesTypeWithCancellation(value, expected, context, true)
}

// valueMatchesNativeArgumentType preserves ordinary value predicates while
// admitting typed lazy tables from their declared schema. Their iterator
// validates concrete rows as they are consumed, so argument validation must
// not eagerly execute the source pipeline.
func valueMatchesNativeArgumentType(value Value, expected semantic.Type, context *EvaluationContext) (bool, error) {
	if expected.Kind == semantic.TypeNullable {
		if value.Kind() == KindNull || expected.Item == nil {
			return true, nil
		}
		return valueMatchesNativeArgumentType(value, *expected.Item, context)
	}
	if expected.Kind == semantic.TypeTable {
		if value.Kind() != KindTable {
			return false, nil
		}
		if expected.Row == nil || expected.Row.Kind != semantic.TypeRecord {
			return true, nil
		}
		return valueMatchesTableTypeForNativeArgument(value, *expected.Row, context)
	}
	return valueMatchesType(value, expected, context)
}

// valueMatchesTypeForCompletionBoundary validates a callback result while
// allowing the lifecycle owner to observe cancellation after publishing it.
// Evaluation budgets and resource accounting still use the original context.
func valueMatchesTypeForCompletionBoundary(value Value, expected semantic.Type, context *EvaluationContext) (bool, error) {
	return valueMatchesTypeWithCancellation(value, expected, context, false)
}

func valueMatchesTypeWithCancellation(value Value, expected semantic.Type, context *EvaluationContext, checkCancellation bool) (bool, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	return valueMatchesTypeAtDepth(value, expected, context, 0, checkCancellation)
}

func checkValueTypeContext(context *EvaluationContext, checkCancellation bool) error {
	if checkCancellation && context != nil {
		return context.HostContext().Err()
	}
	return nil
}

// valueTypeCheckField reads a record member for a type check without letting the
// host cancellation check in FieldWithContext defeat a completion-boundary
// validation. Materialized records need no evaluation at all.
func valueTypeCheckField(record Value, name string, context *EvaluationContext, checkCancellation bool) (Value, bool, error) {
	if checkCancellation {
		return record.FieldWithContext(name, context)
	}
	if record.kind == KindEmbeddedDocument {
		return record.embeddedDocument.document.exports.FieldWithContext(name, context)
	}
	if record.kind != KindRecord {
		return Value{}, false, ErrTypeMismatch
	}
	if record.lazyFields != nil {
		if index, exists := record.lazyRecordIndex[name]; exists {
			value, err := record.lazyFields[index].Thunk.Force(context)
			return value, true, err
		}
		if record.lazyRecordIndex == nil {
			for _, field := range record.lazyFields {
				if field.Name == name {
					value, err := field.Thunk.Force(context)
					return value, true, err
				}
			}
		}
		return Value{}, false, nil
	}
	value, ok := record.Field(name)
	return value, ok, nil
}

func valueTypeRecordScratchBytes(actualFields, expectedFields int, closed bool) (int64, error) {
	// 24 bytes per map/slice slot is the runtime's conservative accounting unit.
	actual, expected := int64(actualFields), int64(expectedFields)
	perSlot := int64(24)
	if closed {
		perSlot = 48
	} // maps plus names slice/allow-list
	maximum := int64(1<<63 - 1)
	if actual < 0 || expected < 0 || actual > maximum/perSlot || expected > (maximum-actual*perSlot)/perSlot {
		return 0, fmt.Errorf("record type-check scratch size overflow")
	}
	return (actual + expected) * perSlot, nil
}

func valueMatchesTypeAtDepth(value Value, expected semantic.Type, context *EvaluationContext, depth int, checkCancellation bool) (bool, error) {
	return valueMatchesTypeAtDepthWithAbsence(value, expected, context, depth, checkCancellation, nil)
}

// optionalNullAbsence answers whether a null field value stands for an omitted
// optional member instead of an explicitly supplied null. Only callers that
// know the value came from a boundary which normalizes omission can answer it.
type optionalNullAbsence func(name string) bool

func valueMatchesTypeAtDepthWithAbsence(value Value, expected semantic.Type, context *EvaluationContext, depth int, checkCancellation bool, absent optionalNullAbsence) (matches bool, resultErr error) {
	if depth > maxValueTypeCheckDepth {
		return false, ErrValueTypeCheckDepthLimit
	}
	if err := checkValueTypeContext(context, checkCancellation); err != nil {
		return false, err
	}
	switch expected.Kind {
	case semantic.TypeVariable:
		// An unresolved generic variable has no concrete runtime contract yet.
		// Eager evaluator calls specialize native signatures before validation;
		// lazy calls must remain permissive rather than rejecting every value.
		return value.IsValid(), nil
	case semantic.TypeUnknown, semantic.TypeAny:
		return value.IsValid(), nil
	case semantic.TypeNull:
		return value.Kind() == KindNull, nil
	case semantic.TypeNullable:
		if value.Kind() == KindNull {
			return true, nil
		}
		if expected.Item == nil {
			return true, nil
		}
		return valueMatchesTypeAtDepthWithAbsence(value, *expected.Item, context, depth+1, checkCancellation, absent)
	case semantic.TypePrimitive:
		switch expected.Name {
		case "any":
			return value.IsValid(), nil
		case "null":
			return value.Kind() == KindNull, nil
		case "logical":
			return value.Kind() == KindLogical, nil
		case "number":
			return value.Kind() == KindNumber, nil
		case "text":
			return value.Kind() == KindText, nil
		case "function":
			return value.Kind() == KindFunction, nil
		case "type":
			return value.Kind() == KindType, nil
		case "table":
			return value.Kind() == KindTable, nil
		case "record":
			return value.IsRecordLike(), nil
		case "list":
			return value.Kind() == KindList, nil
		case "date":
			temporal, ok := value.Temporal()
			return ok && temporal.Kind() == TemporalDate, nil
		case "time":
			temporal, ok := value.Temporal()
			return ok && temporal.Kind() == TemporalTime, nil
		case "datetime":
			temporal, ok := value.Temporal()
			return ok && temporal.Kind() == TemporalDateTime, nil
		case "datetimezone":
			temporal, ok := value.Temporal()
			return ok && temporal.Kind() == TemporalDateTimeZone, nil
		case "duration":
			_, ok := value.Duration()
			return ok, nil
		default:
			return false, nil
		}
	case semantic.TypeList:
		if value.Kind() != KindList {
			return false, nil
		}
		if expected.Item == nil || semanticTypeIsUnconstrained(*expected.Item) {
			return true, nil
		}
		// Traverse through the shared ListIterator so materialized and generated
		// lists consume the same row budget. ListLengthWithContext would fully
		// consume a generated list before this pass, while direct ListItem calls
		// would let materialized lists bypass row accounting entirely.
		iterator, err := NewListIterator(value, context)
		if err != nil {
			return false, err
		}
		defer iterator.Close()
		for {
			item, ok, nextErr := iterator.NextWithContext(context)
			if nextErr != nil {
				return false, nextErr
			}
			if !ok {
				return true, nil
			}
			matches, matchErr := valueMatchesTypeAtDepthWithAbsence(item, *expected.Item, context, depth+1, checkCancellation, absent)
			if matchErr != nil || !matches {
				return matches, matchErr
			}
		}
	case semantic.TypeRecord:
		recordValue, recordOK := value.recordBackingValue()
		if !recordOK {
			return false, nil
		}
		actualCount := len(recordValue.record)
		if recordValue.lazyFields != nil {
			actualCount = len(recordValue.lazyFields)
		}
		scratchBytes, err := valueTypeRecordScratchBytes(actualCount, len(expected.Fields), !expected.Open)
		if err != nil {
			return false, err
		}
		scratchReservation := newRetainedByteReservation(context)
		if err := scratchReservation.Reserve(scratchBytes); err != nil {
			return false, fmt.Errorf("record type-check scratch: %w", err)
		}
		defer func() {
			if releaseErr := scratchReservation.Release(); releaseErr != nil {
				resultErr = errors.Join(resultErr, fmt.Errorf("record type-check scratch release: %w", releaseErr))
			}
		}()
		actualNames := make(map[string]struct{}, actualCount)
		if recordValue.lazyFields != nil {
			for _, field := range recordValue.lazyFields {
				if err := checkValueTypeContext(context, checkCancellation); err != nil {
					return false, err
				}
				if _, duplicate := actualNames[field.Name]; duplicate {
					return false, nil
				}
				actualNames[field.Name] = struct{}{}
			}
		} else {
			for _, field := range recordValue.record {
				if err := checkValueTypeContext(context, checkCancellation); err != nil {
					return false, err
				}
				if _, duplicate := actualNames[field.Name]; duplicate {
					return false, nil
				}
				actualNames[field.Name] = struct{}{}
			}
		}
		seenFields := make(map[string]struct{}, len(expected.Fields))
		for _, field := range expected.Fields {
			if err := checkValueTypeContext(context, checkCancellation); err != nil {
				return false, err
			}
			if _, duplicate := seenFields[field.Name]; duplicate {
				return false, nil
			}
			seenFields[field.Name] = struct{}{}
		}
		for _, field := range expected.Fields {
			if err := checkValueTypeContext(context, checkCancellation); err != nil {
				return false, err
			}
			actual, found, err := valueTypeCheckField(recordValue, field.Name, context, checkCancellation)
			if err != nil {
				return false, err
			}
			if !found {
				if field.Optional {
					continue
				}
				return false, nil
			}
			// An optional member may be represented as null rather than omitted:
			// the table boundary synthesizes that null for an absent column. The
			// owner of this value decides which nulls mean absence, so an
			// explicitly supplied null is still checked against field.Type.
			if field.Optional && absent != nil && actual.Kind() == KindNull && absent(field.Name) {
				continue
			}
			matches, err := valueMatchesTypeAtDepthWithAbsence(actual, field.Type, context, depth+1, checkCancellation, absent)
			if err != nil || !matches {
				return matches, err
			}
		}
		if !expected.Open {
			var names []string
			if recordValue.lazyFields != nil {
				names = make([]string, len(recordValue.lazyFields))
				for i, field := range recordValue.lazyFields {
					if err := checkValueTypeContext(context, checkCancellation); err != nil {
						return false, err
					}
					names[i] = field.Name
				}
			} else {
				names = make([]string, len(recordValue.record))
				for i, field := range recordValue.record {
					if err := checkValueTypeContext(context, checkCancellation); err != nil {
						return false, err
					}
					names[i] = field.Name
				}
			}
			allowed := make(map[string]struct{}, len(expected.Fields))
			for _, field := range expected.Fields {
				if err := checkValueTypeContext(context, checkCancellation); err != nil {
					return false, err
				}
				allowed[field.Name] = struct{}{}
			}
			for _, name := range names {
				if err := checkValueTypeContext(context, checkCancellation); err != nil {
					return false, err
				}
				if _, ok := allowed[name]; !ok {
					return false, nil
				}
			}
		}
		return true, nil
	case semantic.TypeTable:
		if value.Kind() != KindTable {
			return false, nil
		}
		if expected.Row == nil || expected.Row.Kind != semantic.TypeRecord {
			return true, nil
		}
		return valueMatchesTableTypeAtDepth(value, *expected.Row, context, depth+1, checkCancellation)
	case semantic.TypeFunction:
		if value.Kind() != KindFunction {
			return false, nil
		}
		callable, ok := value.function.(interface{ FunctionType() semantic.Type })
		if !ok {
			return true, nil
		}
		return semantic.IsAssignable(callable.FunctionType(), expected), nil
	default:
		return false, nil
	}
}

// semanticTypeIsUnconstrained reports whether a declared type accepts every
// value, so validating list items against it cannot yield a mismatch. Lazy
// or generic list signatures must not enumerate an unbounded source solely
// to confirm an unconstrained item type.
func semanticTypeIsUnconstrained(expected semantic.Type) bool {
	switch expected.Kind {
	case semantic.TypeUnknown, semantic.TypeVariable, semantic.TypeAny:
		return true
	case semantic.TypePrimitive:
		return strings.EqualFold(strings.TrimSpace(expected.Name), "any")
	case semantic.TypeNullable:
		return expected.Item == nil || semanticTypeIsUnconstrained(*expected.Item)
	default:
		return false
	}
}

func valueTypeTableScratchBytes(expectedFields, columns int) (int64, error) {
	// Each schema entry is represented in a temporary lookup map.
	const bytesPerEntry int64 = 24
	if expectedFields < 0 || columns < 0 {
		return 0, fmt.Errorf("table type-check scratch size overflow")
	}
	maximum := int64(1<<63 - 1)
	expected, actual := int64(expectedFields), int64(columns)
	if expected > maximum/bytesPerEntry || actual > maximum/bytesPerEntry-expected {
		return 0, fmt.Errorf("table type-check scratch size overflow")
	}
	return (expected + actual) * bytesPerEntry, nil
}

// valueMatchesTableType validates the declared row shape and then checks rows
// incrementally. The iterator is always closed, and cleanup failures are
// preserved rather than silently turning a failed traversal into a true type
// predicate.
func valueMatchesTableType(value Value, expectedRow semantic.Type, context *EvaluationContext) (bool, error) {
	return valueMatchesTableTypeAtDepth(value, expectedRow, context, 0, true)
}

func valueMatchesTableTypeAtDepth(value Value, expectedRow semantic.Type, context *EvaluationContext, depth int, checkCancellation bool) (bool, error) {
	return valueMatchesTableTypeAtDepthMode(value, expectedRow, context, depth, checkCancellation, false)
}

// valueMatchesTableTypeForNativeArgument checks a lazy table's declared
// contract without consuming its iterator when the iterator's row-publication
// boundary already enforces every requested field type. This keeps argument
// admission from executing user callbacks as a side effect.
func valueMatchesTableTypeForNativeArgument(value Value, expectedRow semantic.Type, context *EvaluationContext) (bool, error) {
	return valueMatchesTableTypeAtDepthMode(value, expectedRow, context, 0, true, true)
}

func valueMatchesTableTypeAtDepthMode(value Value, expectedRow semantic.Type, context *EvaluationContext, depth int, checkCancellation, allowTypedIteratorSchemaOnly bool) (matches bool, resultErr error) {
	if depth > maxValueTypeCheckDepth {
		return false, ErrValueTypeCheckDepthLimit
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	if err := checkValueTypeContext(context, checkCancellation); err != nil {
		return false, err
	}
	// Value owns an immutable table snapshot; inspect its private backing
	// directly instead of cloning every materialized row for a schema check.
	table := value.table
	if table == nil {
		return false, nil
	}
	columns := table.columns
	scratchBytes, err := valueTypeTableScratchBytes(len(expectedRow.Fields), len(columns))
	if err != nil {
		return false, err
	}
	scratchReservation := newRetainedByteReservation(context)
	if err := scratchReservation.Reserve(scratchBytes); err != nil {
		return false, fmt.Errorf("table type-check schema maps: %w", err)
	}
	defer func() {
		if releaseErr := scratchReservation.Release(); releaseErr != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("table type-check schema maps release: %w", releaseErr))
		}
	}()
	seenFields := make(map[string]struct{}, len(expectedRow.Fields))
	for _, field := range expectedRow.Fields {
		if err := checkValueTypeContext(context, checkCancellation); err != nil {
			return false, err
		}
		if _, duplicate := seenFields[field.Name]; duplicate {
			return false, nil
		}
		seenFields[field.Name] = struct{}{}
	}
	columnIndexes := make(map[string]int, len(columns))
	for index, column := range columns {
		if err := checkValueTypeContext(context, checkCancellation); err != nil {
			return false, err
		}
		if _, duplicate := columnIndexes[column.Name]; duplicate {
			return false, nil
		}
		columnIndexes[column.Name] = index
	}
	for _, field := range expectedRow.Fields {
		if err := checkValueTypeContext(context, checkCancellation); err != nil {
			return false, err
		}
		index, found := columnIndexes[field.Name]
		if !found {
			if !field.Optional {
				return false, nil
			}
			continue
		}
		// The column carries the same optionality contract as the row type, so
		// the schema is the authority that names an omitted member.
		columnType := semanticTypeFromName(columns[index].TypeName)
		if columns[index].Type != nil {
			columnType = *columns[index].Type
		}
		if !semantic.IsAssignable(columnType, field.Type) {
			return false, nil
		}
	}
	if !expectedRow.Open {
		for _, column := range columns {
			if err := checkValueTypeContext(context, checkCancellation); err != nil {
				return false, err
			}
			if _, known := seenFields[column.Name]; !known {
				return false, nil
			}
		}
	}
	// Native argument admission must not enumerate a repeatable lazy source
	// merely to prove a contract that its validating iterator enforces when
	// each row is published. Require structural column types (not legacy
	// TypeName metadata), and preserve optional-column absence semantics.
	if allowTypedIteratorSchemaOnly && table.iteratorFactory != nil &&
		tableIteratorSchemaEnforcesRowType(columns, columnIndexes, expectedRow) {
		return true, nil
	}
	// A row may represent an omitted optional column as null. That synthesized
	// null is the runtime's absence marker, while an explicitly supplied null
	// still has to satisfy the declared column type.
	absentOptional := func(name string) bool {
		index, found := columnIndexes[name]
		return found && columns[index].Optional
	}
	// A materialized table owns its row slice; walk it directly. Going through
	// the iterator would consult host cancellation, which a completion
	// boundary must not do, and would charge row normalization twice.
	if table.iteratorFactory == nil {
		for rowIndex, row := range table.rows {
			if err := checkValueTypeContext(context, checkCancellation); err != nil {
				return false, err
			}
			rowMatches, matchErr := valueMatchesTypeAtDepthWithAbsence(row, expectedRow, context, depth+1, checkCancellation, absentOptional)
			if matchErr != nil {
				return false, fmt.Errorf("table row %d: %w", rowIndex, matchErr)
			}
			if !rowMatches {
				return false, nil
			}
		}
		return true, nil
	}
	iterator, err := table.Iterate()
	if err != nil {
		return false, err
	}
	defer func() {
		if closeErr := iterator.Close(); closeErr != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("Value.Is table iterator close: %w", closeErr))
		}
	}()
	rowIndex := 0
	for {
		if err := checkValueTypeContext(context, checkCancellation); err != nil {
			return false, err
		}
		row, ok, nextErr := iterator.Next(context)
		if nextErr != nil {
			return false, fmt.Errorf("table row %d: %w", rowIndex, nextErr)
		}
		if !ok {
			return true, nil
		}
		rowMatches, matchErr := valueMatchesTypeAtDepthWithAbsence(row, expectedRow, context, depth+1, checkCancellation, absentOptional)
		if matchErr != nil {
			return false, fmt.Errorf("table row %d: %w", rowIndex, matchErr)
		}
		if !rowMatches {
			return false, nil
		}
		rowIndex++
	}
}

// tableIteratorSchemaEnforcesRowType reports whether the validating iterator
// can enforce every field in expectedRow without a separate eager traversal.
// Structural Type annotations are required because legacy TypeName values are
// descriptive metadata and are not checked by row normalization.
func tableIteratorSchemaEnforcesRowType(columns []TableColumn, indexes map[string]int, expectedRow semantic.Type) bool {
	for _, field := range expectedRow.Fields {
		index, found := indexes[field.Name]
		if !found {
			if field.Optional {
				continue
			}
			return false
		}
		column := columns[index]
		// An unconstrained expected field needs no per-row type predicate.
		// Its schema compatibility was already checked above, and requiring a
		// structural Type annotation here would unnecessarily force lazy
		// pipelines whose remaining columns are intentionally typed as any.
		if semanticTypeIsUnconstrained(field.Type) {
			continue
		}
		if column.Type == nil || !semantic.IsAssignable(*column.Type, field.Type) {
			return false
		}
		// An optional physical column can synthesize null for an omitted cell.
		// A required, non-nullable expected field cannot accept that value.
		if column.Optional && !field.Optional && field.Type.Kind != semantic.TypeNullable {
			return false
		}
	}
	return true
}


func typeOnlyStandardLibraryFunctions() []*NativeFunction {
	return []*NativeFunction{
		stdlibFunction("Type.Is", []string{"type1", "type2"}, nil, func(args []Value, _ *EvaluationContext) (Value, error) {
			first, ok1 := args[0].TypeInfo()
			second, ok2 := args[1].TypeInfo()
			if !ok1 || !ok2 {
				return Value{}, fmt.Errorf("Type.Is: arguments must be type values")
			}
			return LogicalValue(semantic.IsAssignable(first, second)), nil
		}),
		stdlibFunction("Type.IsNullable", []string{"type"}, nil, func(args []Value, _ *EvaluationContext) (Value, error) {
			typeInfo, ok := args[0].TypeInfo()
			if !ok {
				return Value{}, fmt.Errorf("Type.IsNullable: argument must be a type value")
			}
			return LogicalValue(typeInfo.Kind == semantic.TypeNullable), nil
		}),
		stdlibFunction("Type.NonNullable", []string{"type"}, nil, func(args []Value, _ *EvaluationContext) (Value, error) {
			typeInfo, ok := args[0].TypeInfo()
			if !ok {
				return Value{}, fmt.Errorf("Type.NonNullable: argument must be a type value")
			}
			if typeInfo.Kind == semantic.TypeNullable {
				if typeInfo.Item == nil {
					return TypeValue(semantic.UnknownType()), nil
				}
				return TypeValue(*typeInfo.Item), nil
			}
			return TypeValue(typeInfo), nil
		}),
		stdlibFunction("Type.ListItem", []string{"type"}, nil, func(args []Value, _ *EvaluationContext) (Value, error) {
			typeInfo, ok := args[0].TypeInfo()
			if !ok || typeInfo.Kind != semantic.TypeList {
				return Value{}, fmt.Errorf("Type.ListItem: argument must be a list type")
			}
			return TypeValue(typeOrUnknown(typeInfo.Item)), nil
		}),
		stdlibFunction("Type.TableRow", []string{"type"}, nil, func(args []Value, _ *EvaluationContext) (Value, error) {
			typeInfo, ok := args[0].TypeInfo()
			if !ok || typeInfo.Kind != semantic.TypeTable {
				return Value{}, fmt.Errorf("Type.TableRow: argument must be a table type")
			}
			return TypeValue(typeOrUnknown(typeInfo.Row)), nil
		}),
		stdlibFunction("Type.FunctionReturn", []string{"type"}, nil, func(args []Value, _ *EvaluationContext) (Value, error) {
			typeInfo, ok := args[0].TypeInfo()
			if !ok || typeInfo.Kind != semantic.TypeFunction {
				return Value{}, fmt.Errorf("Type.FunctionReturn: argument must be a function type")
			}
			return TypeValue(typeOrUnknown(typeInfo.Return)), nil
		}),
		stdlibFunction("Type.RecordFields", []string{"type"}, nil, func(args []Value, _ *EvaluationContext) (Value, error) {
			typeInfo, ok := args[0].TypeInfo()
			if !ok || typeInfo.Kind != semantic.TypeRecord {
				return Value{}, fmt.Errorf("Type.RecordFields: argument must be a record type")
			}
			if err := validateUniqueTypeFieldNames(typeInfo.Fields, "Type.RecordFields"); err != nil {
				return Value{}, err
			}
			fields := make([]RecordField, 0, len(typeInfo.Fields))
			for _, field := range typeInfo.Fields {
				descriptor, err := RecordValue(
					RecordField{Name: "Type", Value: TypeValue(field.Type)},
					RecordField{Name: "Optional", Value: LogicalValue(field.Optional)},
				)
				if err != nil {
					return Value{}, err
				}
				fields = append(fields, RecordField{Name: field.Name, Value: descriptor})
			}
			return RecordValue(fields...)
		}),
		stdlibFunction("Type.FunctionParameters", []string{"type"}, nil, func(args []Value, _ *EvaluationContext) (Value, error) {
			typeInfo, ok := args[0].TypeInfo()
			if !ok || typeInfo.Kind != semantic.TypeFunction {
				return Value{}, fmt.Errorf("Type.FunctionParameters: argument must be a function type")
			}
			parameterNames, err := functionParameterNames(typeInfo.Parameters)
			if err != nil {
				return Value{}, fmt.Errorf("Type.FunctionParameters: %w", err)
			}
			fields := make([]RecordField, 0, len(typeInfo.Parameters))
			for i, parameter := range typeInfo.Parameters {
				name := parameterNames[i]
				descriptor, err := RecordValue(
					RecordField{Name: "Type", Value: TypeValue(parameter.Type)},
					RecordField{Name: "Optional", Value: LogicalValue(parameter.Optional)},
				)
				if err != nil {
					return Value{}, err
				}
				fields = append(fields, RecordField{Name: name, Value: descriptor})
			}
			return RecordValue(fields...)
		}),
	}
}

// typeOrUnknown normalizes absent nested semantic descriptors to Unknown.
func typeOrUnknown(value *semantic.Type) semantic.Type {
	if value == nil {
		return semantic.UnknownType()
	}
	return *value
}

func validateUniqueTypeFieldNames(fields []semantic.TypeField, function string) error {
	seen := make(map[string]struct{}, len(fields))
	for _, field := range fields {
		if _, duplicate := seen[field.Name]; duplicate {
			return fmt.Errorf("%s: duplicate field name %q", function, field.Name)
		}
		seen[field.Name] = struct{}{}
	}
	return nil
}

func functionParameterNames(parameters []semantic.FunctionTypeParameter) ([]string, error) {
	names := make([]string, len(parameters))
	seen := make(map[string]struct{}, len(parameters))
	for i, parameter := range parameters {
		name := parameter.Name
		if name == "" {
			name = fmt.Sprintf("arg%d", i+1)
		}
		if _, duplicate := seen[name]; duplicate {
			return nil, fmt.Errorf("duplicate parameter name %q", name)
		}
		seen[name] = struct{}{}
		names[i] = name
	}
	return names, nil
}
